package bytecode

import (
	"errors"
	"fmt"
	"geblang/internal/native"
	"geblang/internal/parser"
	"geblang/internal/runtime"
	"geblang/internal/typealias"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// classDeclaredError reports a same-module class used before its declaration ran, matching the evaluator.
func (vm *VM) classDeclaredError(classIndex int64) error {
	if !vm.classDeclTracking || classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return nil
	}
	classInfo := &vm.curMod.Chunk.Classes[classIndex]
	if classInfo.DeclMarker <= 0 {
		return nil
	}
	slot := classInfo.DeclMarker - 1
	if vm.globalDeclared(slot) && !vm.decoratingClasses[classIndex] {
		return nil
	}
	return fmt.Errorf("%q is not declared", classInfo.Name)
}

// interfaceDeclaredError is classDeclaredError for a same-module interface.
func (vm *VM) interfaceDeclaredError(index int64) error {
	if !vm.classDeclTracking || index < 0 || int(index) >= len(vm.curMod.Chunk.Interfaces) {
		return nil
	}
	iface := &vm.curMod.Chunk.Interfaces[index]
	if iface.DeclMarker <= 0 {
		return nil
	}
	slot := iface.DeclMarker - 1
	if vm.globalDeclared(slot) {
		return nil
	}
	return fmt.Errorf("%q is not declared", iface.Name)
}

// interfaceDeclarationRan reports whether a same-module interface has been declared yet, as a plain reference requires.
func (vm *VM) interfaceDeclarationRan(name string) bool {
	for i := range vm.curMod.Chunk.Interfaces {
		if vm.curMod.Chunk.Interfaces[i].Name == name {
			return vm.interfaceDeclaredError(int64(i)) == nil
		}
	}
	return true
}

func (vm *VM) constructClass(instruction Instruction, ip int) (int, error) {
	if len(instruction.Operands) != 2 && len(instruction.Operands) != 3 {
		return 0, vm.fatalError(instruction, "construct class instruction has invalid operands")
	}
	classIndex := instruction.Operands[0]
	argc := int(instruction.Operands[1])
	if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return 0, vm.runtimeError(instruction, "class index out of range")
	}
	if err := vm.classDeclaredError(classIndex); err != nil {
		return 0, vm.runtimeError(instruction, "%s", err.Error())
	}
	// Slot 0 is reserved for the receiver so the constructor call reuses this buffer.
	callBuf := make([]runtime.Value, argc+1)
	args := callBuf[1:]
	for i := argc - 1; i >= 0; i-- {
		value, err := vm.pop()
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		args[i] = value
	}
	if len(instruction.Operands) == 3 {
		if err := vm.chosenAccepts(instruction, instruction.Operands[2], args, 1); err != nil {
			return 0, err
		}
		vm.chosenOverload = instruction.Operands[2] + 1
	}
	return vm.constructClassBuffered(instruction, ip, classIndex, callBuf, false)
}

// chosenAccepts checks args against the overload the compiler chose by the names of a call.
func (vm *VM) chosenAccepts(instruction Instruction, index int64, args []runtime.Value, paramOffset int) error {
	if vm.runtimeArgumentsMatch(&vm.curMod.Chunk.Functions[index], args, paramOffset) {
		return nil
	}
	return vm.typedFault(instruction, "TypeError", vm.argumentMismatchMessage(&vm.curMod.Chunk.Functions[index], args, paramOffset, nil))
}

func (vm *VM) constructClassWithArgs(instruction Instruction, ip int, classIndex int64, args []runtime.Value, raw bool) (int, error) {
	callBuf := make([]runtime.Value, len(args)+1)
	copy(callBuf[1:], args)
	return vm.constructClassBuffered(instruction, ip, classIndex, callBuf, raw)
}

// constructClassBuffered constructs from callBuf[1:]; callBuf[0] is filled with the instance.
func (vm *VM) constructClassBuffered(instruction Instruction, ip int, classIndex int64, callBuf []runtime.Value, raw bool) (int, error) {
	args := callBuf[1:]
	classInfo := &vm.curMod.Chunk.Classes[classIndex]
	// Consumed before field initializers can inherit or clear them.
	explicitBindings := vm.pendingTypeBindings
	vm.pendingTypeBindings = nil
	literalArgs := vm.pendingLiteralArgs
	vm.pendingLiteralArgs = nil
	chosen := vm.chosenOverload
	vm.chosenOverload = 0
	if !raw {
		if decorated, ok := vm.decoratedClass(classIndex); ok {
			switch dec := decorated.(type) {
			case runtime.BytecodeClass:
				if dec.Index != classIndex {
					return vm.constructDecoratedClass(instruction, ip, dec, args)
				}
			default:
				result, err := vm.callCallable(decorated, args)
				if err != nil {
					return vm.propagateDecoratedClassError(instruction, ip, err)
				}
				classInfo := &vm.curMod.Chunk.Classes[classIndex]
				if instance, ok := result.(*runtime.Instance); ok && instance != nil && instance.Class != nil && instance.Class.Name != classInfo.Name {
					instance.ExtraTypeNames = append(instance.ExtraTypeNames, classInfo.Name)
				}
				vm.push(result)
				return ip, nil
			}
		}
	}
	plan := vm.constructPlanFor(classIndex)
	if reason, abstract := vm.planAbstractness(plan, classInfo); abstract {
		thrown := runtime.Error{Class: "RuntimeError", Message: reason}
		vm.pendingThrow = &thrown
		return vm.jumpToExceptionHandler(instruction, ip)
	}
	class, freezes := plan.class, plan.freezes
	if class == nil {
		class = vm.RuntimeClassValue(classIndex)
		freezes = runtime.FreezesInstances(class)
	}
	var instance *runtime.Instance
	if plan.shape != nil {
		instance = runtime.NewShapedInstance(class, plan.shape)
	} else {
		instance = runtime.NewInstance(class, make(map[string]runtime.Value, plan.fieldHint))
	}
	// Cross-module constructions have no following OpSetTypeBindings.
	if len(explicitBindings) > 0 {
		instance.TypeBindings = map[string]string{}
		for k, v := range explicitBindings {
			instance.TypeBindings[k] = v
		}
	}
	runtime.ResolveInheritedTypeBindings(instance)
	if plan.extendsError {
		instance.Err = &runtime.Error{Class: classInfo.Name, Type: class}
	}
	if err := vm.initializeFields(instruction, instance, plan); err != nil {
		var barrier fieldBarrierError
		if errors.As(err, &barrier) {
			return vm.propagateModuleError(instruction, ip, barrier.err)
		}
		return 0, vm.callPropagate(instruction, err)
	}
	if len(classInfo.ConstructorIndices) == 0 {
		var argMessage runtime.String
		var hasArgMessage bool
		if plan.extendsError {
			var err error
			if argMessage, hasArgMessage, err = runtime.ErrorMessageArg(classInfo.Name, args); err != nil {
				return 0, vm.runtimeError(instruction, "%s", err.Error())
			}
		} else if len(args) != 0 {
			return 0, vm.runtimeError(instruction, "%s constructor expects no arguments", classInfo.Name)
		}
		if err := vm.constructAbove(&*classInfo, instance, instruction.Line, true); err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		if hasArgMessage {
			instance.SetErrorMessage(argMessage.Value)
		}
		if err := vm.checkClassConstraints(instruction, &*classInfo, instance.TypeBindings); err != nil {
			return 0, err
		}
		if freezes {
			instance.Frozen = true
		}
		instance.LockFields(class.SetOnceFields)
		if plan.destructible {
			vm.lifetime.Track(instance)
		}
		vm.push(instance)
		return ip, nil
	}
	var functionIndex int64
	var err error
	if chosen > 0 {
		functionIndex = chosen - 1
	} else if len(explicitBindings) == 0 && vm.singleConstructorMatch(plan, args) {
		functionIndex = plan.ctor
	} else {
		functionIndex, err = vm.pickRuntimeFunction(instruction, plainOverload(classInfo.Name), classInfo.ConstructorIndices, args, 1, explicitBindings)
	}
	if err != nil && literalArgs != nil && len(explicitBindings) == 0 {
		// A cross-module construction reaches here untyped: an int literal fits its float/decimal parameter only once typed.
		functionIndex, err = vm.selectRuntimeFunctionLiterals(instruction, plainOverload(classInfo.Name), classInfo.ConstructorIndices, args, 1, literalArgs, boundNames(instance.BindingsIn(class)))
		literalArgs = nil
	}
	if err != nil {
		return 0, err
	}
	if literalArgs != nil && !(functionIndex == plan.ctor && plan.ctorInertLits && len(explicitBindings) == 0 && !instance.HasTypeBindings()) {
		vm.typeLiteralArgs(&vm.curMod.Chunk.Functions[functionIndex], args, 1, literalArgs, mergedTypeBindings(explicitBindings, instance.BindingsIn(class)))
	}
	if len(explicitBindings) > 0 {
		if msg, ok := vm.settleConstructorArgs(functionIndex, args, explicitBindings); !ok {
			return vm.throwTyped(instruction, ip, "TypeError", msg)
		}
		vm.pendingTypeBindings = explicitBindings
	}
	if decorated, ok, err := vm.decoratedConstructor(functionIndex); err != nil {
		return 0, vm.callPropagate(instruction, err)
	} else if ok {
		return vm.constructDecorated(instruction, ip, classInfo, plan, freezes, functionIndex, decorated, args, instance)
	}
	callBuf[0] = instance
	nextIP, lean := vm.enterLeanConstructor(&vm.curMod.Chunk.Functions[functionIndex], callBuf, instance, ip, instruction.Line)
	if !lean {
		nextIP, err = vm.startPrevalidatedFunction(instruction, ip, &vm.curMod.Chunk.Functions[functionIndex], callBuf, instance)
		if err != nil {
			return 0, err
		}
	}
	if freezes && len(vm.frames) > 0 {
		vm.frames[len(vm.frames)-1].isImmutableClass = true
	}
	if len(class.SetOnceFields) > 0 && len(vm.frames) > 0 {
		vm.frames[len(vm.frames)-1].immutableFieldsToLock = class.SetOnceFields
		vm.frames[len(vm.frames)-1].lockInstance = instance
	}
	// Mark the frame so OpReturn registers the constructed instance
	// in the destructible-instances list once construction succeeds.
	if plan.destructible && len(vm.frames) > 0 {
		vm.frames[len(vm.frames)-1].isDestructibleConstructor = true
	}
	// Persist inferred class type parameter bindings onto the instance.
	if len(classInfo.TypeParameters) > 0 && len(vm.frames) > 0 {
		classParamSet := map[string]bool{}
		for _, p := range classInfo.TypeParameters {
			classParamSet[p] = true
		}
		frame := vm.frames[len(vm.frames)-1]
		for name, typeName := range frame.typeBindings {
			if classParamSet[name] {
				if instance.TypeBindings == nil {
					instance.TypeBindings = map[string]string{}
				}
				instance.TypeBindings[name] = typeName
			}
		}
		runtime.ResolveInheritedTypeBindings(instance)
	}
	if len(classInfo.TypeParamConstraintExprs) > 0 && len(vm.frames) > 0 {
		vm.frames[len(vm.frames)-1].constraintInstance = instance
	}
	return nextIP, nil
}

func (vm *VM) constructDecoratedClass(instruction Instruction, ip int, replacement runtime.BytecodeClass, args []runtime.Value) (int, error) {
	return vm.constructClassWithArgs(instruction, ip, replacement.Index, args, false)
}

// runtimeFieldsForClass builds the per-field metadata on a
// runtime.Class. The slice is consumed by cross-chunk reflect.fields
// when the receiving VM can't look up the class by index in its own
// chunk. Decorators ride along so framework reflection sees the
// originating chunk's annotations from any other module.
func (vm *VM) runtimeFieldsForClass(classInfo *ClassInfo) []runtime.Field {
	fields := make([]runtime.Field, 0, len(classInfo.FieldNames))
	for i, name := range classInfo.FieldNames {
		field := runtime.Field{Name: name, FromInterface: int64(i) >= classInfo.OwnFieldCount}
		if i < len(classInfo.FieldDefaults) && classInfo.FieldDefaults[i] >= 0 && classInfo.FieldDefaults[i] < int64(vm.constantsLen()) {
			field.DefaultValue = vm.constantValue(classInfo.FieldDefaults[i])
		}
		if i < len(classInfo.FieldDefaultFuncs) && classInfo.FieldDefaultFuncs[i] >= 0 {
			field.DefaultFunc = vm.foreignFieldDefault(classInfo.FieldDefaultFuncs[i])
		}
		if i < len(classInfo.FieldCheckTypes) && classInfo.FieldCheckTypes[i] != "" {
			field.TypeName = classInfo.FieldCheckTypes[i]
		} else if i < len(classInfo.FieldTypes) {
			field.TypeName = classInfo.FieldTypes[i]
		}
		if i < len(classInfo.FieldDecorators) && len(classInfo.FieldDecorators[i]) > 0 {
			field.DecoratorMeta = append([]runtime.DecoratorMetadata(nil), classInfo.FieldDecorators[i]...)
		}
		fields = append(fields, field)
	}
	extras, _ := vm.foreignInterfaceFields(classInfo)
	for _, extra := range extras {
		fields = append(fields, runtime.Field{Name: extra.name, TypeName: extra.check, ShownType: extra.shown, FromInterface: true})
	}
	return fields
}

func (vm *VM) runtimeMethodWrappers(classIndex int64) map[string][]runtime.Function {
	if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return nil
	}
	classInfo := &vm.curMod.Chunk.Classes[classIndex]
	loader := vm.moduleLoader
	methods := map[string][]runtime.Function{}
	for key, indices := range classInfo.Methods {
		methodKey := key
		methodIndices := append([]int64(nil), indices...)
		if len(methodIndices) == 0 {
			continue
		}
		name := methodKey
		firstIndex := methodIndices[0]
		if firstIndex >= 0 && int(firstIndex) < len(vm.curMod.Chunk.Functions) && vm.curMod.Chunk.Functions[firstIndex].Name != "" {
			name = vm.curMod.Chunk.Functions[firstIndex].Name
		}
		if loader != nil {
			// Data-only dispatch: the wrapper closes over the loader (not this VM), so it pins nothing and routes each call to an exclusive worker.
			methods[methodKey] = []runtime.Function{{
				Name:   name,
				Target: "method",
				Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
					if this == nil || this.Class == nil {
						return nil, fmt.Errorf("method receiver is not available")
					}
					return loader.CallModuleMethod(this.Class.Module, this.Class.Name, methodKey, this, args, nil)
				},
				NativeFrom: func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
					if this == nil || this.Class == nil {
						return nil, fmt.Errorf("method receiver is not available")
					}
					invoker, _ := caller.(*VM)
					return loader.CallModuleMethod(this.Class.Module, this.Class.Name, methodKey, this, args, invoker)
				},
			}}
			continue
		}
		// No loader (single-VM context): the wrapper closes over this VM, so keep it out of the pool while an instance can still call it.
		vm.noteEscape()
		methods[methodKey] = []runtime.Function{{
			Name:   name,
			Target: "method",
			Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
				if this == nil {
					return nil, fmt.Errorf("method receiver is not available")
				}
				functionIndex, err := vm.selectRuntimeFunction(Instruction{}, plainOverload(methodKey), methodIndices, args, 1)
				if err != nil {
					return nil, err
				}
				if err := vm.ensureCallableDecorators(); err != nil {
					return nil, err
				}
				if decorated, ok := vm.decoratedFunc(functionIndex); ok {
					return vm.callDecoratedMethod(functionIndex, decorated, args, this)
				}
				callArgs := append([]runtime.Value{this}, args...)
				return vm.CallFunctionRaw(functionIndex, callArgs)
			},
		}}
	}
	return methods
}

func (vm *VM) getField(instruction Instruction, ip int) (int, error) {
	if n := len(vm.stack); n > 0 && len(instruction.Operands) > 0 && vm.stack[n-1].Kind == runtime.VMKindBoxed {
		if constants := vm.curMod.Chunk.Constants; uint64(instruction.Operands[0]) < uint64(len(constants)) {
			if name, ok := constants[instruction.Operands[0]].(runtime.String); ok {
				switch receiver := vm.stack[n-1].Boxed.(type) {
				case *runtime.Instance:
					if receiver.Err == nil {
						if value, found := vm.readFieldAtSite(receiver, name.Value, ip); found {
							vm.cacheFieldShape(receiver.Class, name.Value, true)
							vm.stack[n-1] = runtime.VMValueFromValue(value)
							return ip, nil
						}
					}
				case *runtime.Module:
					if vm.readModuleExport(receiver, name.Value, instruction.Operands[0], ip) {
						return ip, nil
					}
				}
			}
		}
	}
	name, err := vm.constantString(instruction, "field name must be string")
	if err != nil {
		return 0, err
	}
	receiver, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	if enumDef, ok := receiver.(*runtime.EnumDef); ok {
		member, err := runtime.EnumVariantMember(enumDef, name)
		if err != nil {
			return 0, vm.runtimeError(instruction, "%s", err.Error())
		}
		vm.push(member)
		return ip, nil
	}
	if ev, ok := receiver.(runtime.EnumVariant); ok {
		if name == "variant" {
			vm.push(runtime.String{Value: ev.Variant})
			return ip, nil
		}
		if name == "fields" {
			vm.push(&runtime.List{Elements: ev.Fields})
			return ip, nil
		}
		if name == "value" {
			if value, ok := runtime.EnumVariantBackingValue(ev); ok {
				vm.push(value)
				return ip, nil
			}
		}
		if idx, err2 := strconv.Atoi(name); err2 == nil && idx >= 0 && idx < len(ev.Fields) {
			vm.push(ev.Fields[idx])
			return ip, nil
		}
		if method, found := vm.resolveEnumMethod(ev.Enum, strings.ToLower(name)); found {
			vm.push(vm.enumMethodValue(ev, method, vm.enumMethodName(method, name)))
			return ip, nil
		}
		return 0, vm.runtimeError(instruction, "enum variant %s.%s has no field %s", ev.Enum.Name, ev.Variant, name)
	}
	instance, ok := receiver.(*runtime.Instance)
	if !ok {
		if module, ok := receiver.(*runtime.Module); ok {
			value, ok := vm.moduleExport(module, name)
			if !ok {
				value, ok = vm.nativeFallbackMember(module, name)
			}
			if !ok {
				return 0, vm.runtimeError(instruction, "module %s has no export %s%s", moduleLabel(module), name, vm.shadowNote(module.Canonical))
			}
			vm.push(value)
			return ip, nil
		}
		if typeVal, ok := receiver.(runtime.Type); ok {
			if len(instruction.Operands) < 2 || instruction.Operands[1] != getFieldTypeNamespace {
				return 0, vm.runtimeError(instruction, "%s", native.UnknownMethodError("Type", name).Error())
			}
			if v, ok := vm.builtinValue(typeVal.Name, name); ok {
				vm.push(v)
				return ip, nil
			}
			return 0, vm.runtimeError(instruction, "%s has no static member %s", typeVal.Name, name)
		}
		if class, ok := receiver.(runtime.BytecodeClass); ok {
			if class.Module == vm.moduleName && int(class.Index) >= 0 && int(class.Index) < len(vm.curMod.Chunk.Classes) {
				classInfo := &vm.curMod.Chunk.Classes[class.Index]
				if value, found, rerr := vm.resolveStaticMember(class.Index, name); rerr != nil {
					return 0, vm.runtimeError(instruction, "%s", rerr.Error())
				} else if found {
					vm.push(value)
					return ip, nil
				}
				if indices, ok := vm.lookupStaticMethod(classInfo, "__getStatic"); ok {
					functionIndex, err := vm.selectRuntimeFunction(instruction, plainOverload("__getStatic"), indices, []runtime.Value{runtime.String{Value: name}}, 0)
					if err != nil {
						return 0, err
					}
					return vm.startResolved(instruction, ip, functionIndex, nil, []runtime.Value{runtime.String{Value: name}}, nil)
				}
				return 0, vm.runtimeError(instruction, "unknown static member %s.%s", class.Name, name)
			}
			if vm.moduleLoader != nil {
				if value, found := vm.moduleStaticValue(class.Module, class.Name, name); found {
					vm.push(value)
					return ip, nil
				}
				if value, found := vm.moduleLoader.StaticMethodValueForModuleClass(class.Module, class.Name, name); found {
					vm.push(value)
					return ip, nil
				}
				if value, found, err := vm.moduleLoader.CallModuleStaticMethodByName(class.Module, class.Name, "__getStatic", []runtime.Value{runtime.String{Value: name}}, vm); found {
					if err != nil {
						return vm.propagateModuleError(instruction, ip, err)
					}
					vm.push(value)
					return ip, nil
				}
			}
			return 0, vm.runtimeError(instruction, "unknown static member %s.%s", class.Name, name)
		}
		if class, ok := receiver.(*runtime.Class); ok && runtime.IsBuiltinErrorClassValue(class) {
			return 0, vm.runtimeError(instruction, "unknown static member %s.%s", class.Name, name)
		}
		if errValue, ok := receiver.(runtime.Error); ok {
			if value, ok := runtime.ErrorMember(&errValue, name); ok {
				vm.push(value)
				return ip, nil
			}
			if v, ok := errValue.Fields[name]; ok {
				vm.push(v)
				return ip, nil
			}
			if native.IsErrorMethod(name) {
				vm.push(vm.primitiveMethodValue(errValue, name))
				return ip, nil
			}
			return 0, vm.runtimeError(instruction, "%s has no field %s", errValue.Class, name)
		}
		if task, ok := receiver.(*runtime.Task); ok {
			switch name {
			case "done":
				vm.push(runtime.Bool{Value: task.Done()})
				return ip, nil
			case "cancelled":
				vm.push(runtime.Bool{Value: task.Cancelled()})
				return ip, nil
			default:
				return 0, vm.runtimeError(instruction, "Task has no field %s", name)
			}
		}
		if r, ok := receiver.(runtime.Range); ok {
			switch name {
			case "start":
				vm.push(runtime.Int{Value: new(big.Int).Set(r.Start)})
				return ip, nil
			case "end":
				vm.push(runtime.Int{Value: new(big.Int).Set(r.End)})
				return ip, nil
			case "step":
				vm.push(runtime.Int{Value: new(big.Int).Set(r.Step)})
				return ip, nil
			case "length":
				vm.push(runtime.Int{Value: r.Length()})
				return ip, nil
			case "first":
				if r.Length().Sign() == 0 {
					vm.push(runtime.Null{})
					return ip, nil
				}
				vm.push(runtime.Int{Value: new(big.Int).Set(r.Start)})
				return ip, nil
			case "last":
				n := r.Length()
				if n.Sign() == 0 {
					vm.push(runtime.Null{})
					return ip, nil
				}
				last := new(big.Int).Mul(r.Step, new(big.Int).Sub(n, big.NewInt(1)))
				last.Add(last, r.Start)
				vm.push(runtime.Int{Value: last})
				return ip, nil
			default:
				return 0, vm.runtimeError(instruction, "range has no field %s", name)
			}
		}
		if name == "length" {
			switch v := receiver.(type) {
			case runtime.String:
				vm.push(runtime.SmallInt{Value: int64(len([]rune(v.Value)))})
				return ip, nil
			case runtime.Bytes:
				vm.push(runtime.SmallInt{Value: int64(len(v.Value))})
				return ip, nil
			case *runtime.List:
				vm.push(runtime.SmallInt{Value: int64(v.Len())})
				return ip, nil
			case runtime.Dict:
				vm.push(runtime.SmallInt{Value: int64(v.Len())})
				return ip, nil
			case runtime.Set:
				vm.push(runtime.SmallInt{Value: int64(v.Len())})
				return ip, nil
			}
		}
		if native.IsPrimitiveMethod(receiver.TypeName(), name) {
			vm.push(vm.primitiveMethodValue(receiver, name))
			return ip, nil
		}
		return 0, vm.runtimeError(instruction, "%s has no field %s", receiver.TypeName(), name)
	}
	if instance.Err != nil {
		if value, ok := runtime.ErrorMember(instance.Err, name); ok {
			vm.push(value)
			return ip, nil
		}
	}
	if value, ok := instance.GetField(name); ok {
		vm.cacheFieldShape(instance.Class, name, true)
		vm.push(value)
		return ip, nil
	}
	for class := instance.Class; class != nil; class = class.Parent {
		methods := class.Methods[strings.ToLower(name)]
		if len(methods) == 0 {
			continue
		}
		if native.IsNativeModule(class.Module) && methods[0].Native != nil {
			vm.push(nativeClassMethodValue(methods[0], instance))
			return ip, nil
		}
		break
	}
	classInfo, classOk := vm.classInfo(instance.Class.Name)
	if !classOk || instance.Class.Module != vm.moduleName {
		// Cross-module instance: bind a method value if one exists.
		if bound, ok := vm.bindCrossModuleMethod(instance, name); ok {
			vm.push(bound)
			return ip, nil
		}
		if vm.inheritsBuiltinErrorMethod(instance, name) {
			vm.push(vm.primitiveMethodValue(instance, name))
			return ip, nil
		}
		if vm.hasForeignMagic(instance, "__get") {
			return vm.callForeignMagic(instruction, ip, instance, "__get", []runtime.Value{runtime.String{Value: name}}, nil)
		}
		return 0, vm.runtimeError(instruction, "%s", vm.missingMemberMessage(instance, name, instance.Class.Name+" has no field "+name, false))
	}
	// A method resolves to a bound-method value, taking priority over __get to match the evaluator.
	if bound, ok := vm.bindLocalMethod(instance, classInfo, name); ok {
		vm.push(bound)
		return ip, nil
	}
	if vm.inheritsBuiltinErrorMethodIn(classInfo, instance, name) {
		vm.push(vm.primitiveMethodValue(instance, name))
		return ip, nil
	}
	if vm.fieldLookupValid && vm.fieldLookupClass == instance.Class && vm.fieldLookupName == name && !vm.fieldLookupHasGetMag {
		return 0, vm.runtimeError(instruction, "%s", vm.missingMemberMessage(instance, name, instance.Class.Name+" has no field "+name, false))
	}
	indices, hasGet := vm.lookupMethod(classInfo, "__get")
	if !hasGet && vm.foreignGetMagic(instance, classInfo) {
		vm.cacheFieldShapeFull(instance.Class, name, false, true, classInfo)
		return vm.callForeignMagic(instruction, ip, instance, "__get", []runtime.Value{runtime.String{Value: name}}, nil)
	}
	vm.cacheFieldShapeFull(instance.Class, name, false, hasGet, classInfo)
	if hasGet {
		functionIndex, err := vm.selectRuntimeFunction(instruction, receiverOverload(instance, "__get"), indices, []runtime.Value{runtime.String{Value: name}}, 1)
		if err != nil {
			return 0, err
		}
		return vm.startResolved(instruction, ip, functionIndex, instance, []runtime.Value{instance, runtime.String{Value: name}}, nil)
	}
	return 0, vm.runtimeError(instruction, "%s", vm.missingMemberMessage(instance, name, instance.Class.Name+" has no field "+name, false))
}

func (vm *VM) foreignGetMagic(instance *runtime.Instance, classInfo *ClassInfo) bool {
	return vm.hasInterfaceDefault(classInfo, "__get") || vm.inheritsAcrossModules(classInfo) && vm.hasForeignMagic(instance, "__get")
}

// hasInterfaceDefault reports whether classInfo's local chain inherits name as a default from an interface in another module.
func (vm *VM) hasInterfaceDefault(classInfo *ClassInfo, name string) bool {
	_, ok := vm.lookupInterfaceFallback(classInfo.Name, strings.ToLower(name))
	return ok
}

func (vm *VM) hasGetMagic(instance *runtime.Instance, classInfo *ClassInfo) bool {
	_, ok := vm.lookupMethod(classInfo, "__get")
	return ok || vm.foreignGetMagic(instance, classInfo)
}

func (vm *VM) cacheFieldShape(class *runtime.Class, name string, onClass bool) {
	if vm.fieldLookupValid && vm.fieldLookupClass == class && vm.fieldLookupName == name && vm.fieldLookupOnClass == onClass {
		return
	}
	vm.fieldLookupClass = class
	vm.fieldLookupName = name
	vm.fieldLookupOnClass = onClass
	vm.fieldLookupHasGetMag = false
	vm.fieldLookupHasSetMag = false
	vm.fieldLookupValid = true
}

func (vm *VM) cacheFieldShapeFull(class *runtime.Class, name string, onClass, hasGet bool, classInfo *ClassInfo) {
	_, hasSet := vm.lookupMethod(classInfo, "__set")
	vm.fieldLookupClass = class
	vm.fieldLookupName = name
	vm.fieldLookupOnClass = onClass
	vm.fieldLookupHasGetMag = hasGet
	vm.fieldLookupHasSetMag = hasSet
	vm.fieldLookupValid = true
}

func (vm *VM) setField(instruction Instruction, ip int) (int, error) {
	if next, err, handled := vm.setFieldAtSite(instruction, ip); handled {
		return next, err
	}
	name, err := vm.constantString(instruction, "field name must be string")
	if err != nil {
		return 0, err
	}
	value, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	receiver, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	if class, ok := receiver.(runtime.BytecodeClass); ok {
		intLiteral := len(instruction.Operands) > 1 && instruction.Operands[1] == setFieldIntLiteral
		return vm.setClassStatic(instruction, ip, class, name, value, intLiteral)
	}
	if class, ok := receiver.(*runtime.Class); ok && runtime.IsBuiltinErrorClassValue(class) {
		return 0, vm.runtimeError(instruction, "unknown static member %s.%s", class.Name, name)
	}
	instance, ok := receiver.(*runtime.Instance)
	if !ok {
		if _, isType := receiver.(runtime.Type); isType {
			return 0, vm.runtimeError(instruction, "%s", native.UnknownMethodError("Type", name).Error())
		}
		return 0, vm.runtimeError(instruction, "%s has no field %s", receiver.TypeName(), name)
	}
	if instance.Frozen {
		return vm.throwTyped(instruction, ip, "ImmutableError", "cannot modify frozen instance of "+instance.Class.Name)
	}
	if instance.LockedFields[name] {
		return vm.throwTyped(instruction, ip, "ImmutableError", "cannot modify immutable field "+name+" of "+instance.Class.Name)
	}
	transformed, err := vm.fieldBarrier(instruction, instance, name, value)
	if err != nil {
		return vm.propagateModuleError(instruction, ip, err)
	}
	value = transformed
	if len(instruction.Operands) > 1 && instruction.Operands[1] == setFieldIntLiteral {
		value = vm.literalFieldValue(instance, name, value)
	}
	if msg, ok := vm.checkFieldWrite(instance, name, &value); !ok {
		return vm.throwTyped(instruction, ip, "TypeError", msg)
	}
	if vm.fieldLookupValid && vm.fieldLookupClass == instance.Class && vm.fieldLookupName == name && vm.fieldLookupOnClass {
		vm.writeField(instance, name, value)
		vm.recordFieldWriteSite(ip, instance, name)
		vm.push(value)
		return ip, nil
	}
	if instance.HasField(name) {
		vm.cacheFieldShape(instance.Class, name, true)
		vm.writeField(instance, name, value)
		vm.recordFieldWriteSite(ip, instance, name)
		vm.push(value)
		return ip, nil
	}
	classInfo, ok := vm.classInfo(instance.Class.Name)
	if !ok || instance.Class.Module != vm.moduleName {
		// The class lives in another chunk, so its __set is reached through the loader; a declared field is written directly.
		if vm.hasForeignMagic(instance, "__set") && !vm.isDeclaredForeignField(instance, name) {
			return vm.callForeignMagic(instruction, ip, instance, "__set", []runtime.Value{runtime.String{Value: name}, value}, value)
		}
		if !vm.isDeclaredForeignField(instance, name) {
			return vm.throwTyped(instruction, ip, "RuntimeError", vm.missingMemberMessage(instance, name, instance.Class.Name+" has no field "+name, true))
		}
		vm.writeField(instance, name, value)
		vm.push(value)
		return ip, nil
	}
	indices, hasSet := vm.lookupMethod(classInfo, "__set")
	vm.cacheFieldShapeFull(instance.Class, name, false, vm.hasGetMagic(instance, classInfo), classInfo)
	if !hasSet && (vm.hasInterfaceDefault(classInfo, "__set") || vm.inheritsAcrossModules(classInfo) && vm.hasForeignMagic(instance, "__set")) && !vm.isDeclaredForeignField(instance, name) {
		vm.fieldLookupHasSetMag = true
		return vm.callForeignMagic(instruction, ip, instance, "__set", []runtime.Value{runtime.String{Value: name}, value}, value)
	}
	vm.fieldLookupHasSetMag = hasSet
	if hasSet {
		functionIndex, err := vm.selectRuntimeFunction(instruction, receiverOverload(instance, "__set"), indices, []runtime.Value{runtime.String{Value: name}, value}, 1)
		if err != nil {
			return 0, err
		}
		return vm.startResolved(instruction, ip, functionIndex, instance, []runtime.Value{instance, runtime.String{Value: name}, value}, value)
	}
	return vm.throwTyped(instruction, ip, "RuntimeError", vm.missingMemberMessage(instance, name, instance.Class.Name+" has no field "+name, true))
}

func (vm *VM) callParentConstructor(instruction Instruction, ip int) (int, error) {
	if len(instruction.Operands) < 2 {
		return 0, vm.fatalError(instruction, "parent constructor instruction has invalid operands")
	}
	classIndex := instruction.Operands[0]
	argc := int(instruction.Operands[1])
	if argc == parentDestructorArgs {
		return vm.callParentDestructor(instruction, ip, classIndex)
	}
	literalArgs := vm.pendingLiteralArgs
	vm.pendingLiteralArgs = nil
	chosen := int64(-1)
	if len(instruction.Operands) == 4 && instruction.Operands[2] == chosenArgMeta {
		chosen = instruction.Operands[3]
	}
	spread := len(instruction.Operands) > 2 && chosen < 0
	var instance *runtime.Instance
	var args, callBuf []runtime.Value
	var names []string
	var fromSpread []bool
	hasNamed := false
	var err error
	if spread {
		if len(instruction.Operands) != 2+argc {
			return 0, vm.fatalError(instruction, "parent constructor instruction argument metadata mismatch")
		}
		if args, names, fromSpread, hasNamed, err = vm.collectSpreadCallArgs(instruction, instruction.Operands[2:], true); err != nil {
			return 0, err
		}
		if instance, _, err = vm.popInstanceAndArgs(instruction, 0); err != nil {
			return 0, err
		}
	} else if callBuf, err = vm.popInstanceCallBuf(instruction, argc); err != nil {
		return 0, err
	} else {
		instance, args = callBuf[0].(*runtime.Instance), callBuf[1:]
	}
	if !spread && argc == 0 && skipImplicitParentCall(instance) {
		vm.push(runtime.Null{})
		return ip, nil
	}
	// Check if the parent is a builtin error class (ParentIndex == -1, ParentName set).
	if classIndex >= 0 && int(classIndex) < len(vm.curMod.Chunk.Classes) {
		classInfo := &vm.curMod.Chunk.Classes[classIndex]
		if isBuiltinErrorClass(classInfo.ParentName) && (classInfo.ParentIndex < 0 || int(classInfo.ParentIndex) >= len(vm.curMod.Chunk.Classes)) {
			if err := runtime.ErrorMessageNames(classInfo.ParentName, names); err != nil {
				return 0, vm.runtimeError(instruction, "%s", err.Error())
			}
			message, given, err := runtime.ErrorMessageArg(classInfo.ParentName, args)
			if err != nil {
				return 0, vm.runtimeError(instruction, "%s", err.Error())
			}
			if given {
				instance.SetErrorMessage(message.Value)
			}
			vm.push(runtime.Null{})
			return ip, nil
		}
		// Cross-module parent: ParentIndex == -1 but ParentName carries a
		// qualified `module.Class` reference. Dispatch through the module
		// loader so the parent's constructor runs against this instance
		// inside its own chunk.
		if classInfo.ParentIndex < 0 && strings.Contains(classInfo.ParentName, ".") {
			if vm.moduleLoader == nil {
				return 0, vm.runtimeError(instruction, "cross-module parent constructor requires a module loader")
			}
			module, parentClass, ok := splitQualifiedClassName(classInfo.ParentName)
			if !ok {
				return 0, vm.runtimeError(instruction, "cross-module parent name %q is malformed", classInfo.ParentName)
			}
			if _, err := vm.moduleLoader.LoadModule(module, module); err != nil {
				return 0, vm.runtimeError(instruction, "load parent module %s: %s", module, err.Error())
			}
			vm.literalHandoff = literalArgs
			if hasNamed {
				_, err = vm.moduleLoader.CallParentInModuleNamed(module, parentClass, parentClass, instance, args, names, fromSpread, vm)
			} else {
				_, err = vm.moduleLoader.CallParentInModule(module, parentClass, parentClass, instance, args, vm)
			}
			vm.literalHandoff = nil
			if err != nil {
				return 0, vm.callPropagate(instruction, vm.boundaryError(err, int(instruction.Line)))
			}
			vm.lockModuleFields(instance, module, parentClass)
			vm.push(runtime.Null{})
			return ip, nil
		}
	}
	parent, parentIndex, err := vm.parentClassInfo(instruction, classIndex)
	if err != nil {
		return 0, err
	}
	if len(parent.ConstructorIndices) == 0 {
		var message runtime.String
		var given bool
		if vm.classExtendsBuiltinError(parent) {
			if err := runtime.ErrorMessageNames(parent.Name, names); err != nil {
				return 0, vm.runtimeError(instruction, "%s", err.Error())
			}
			if message, given, err = runtime.ErrorMessageArg(parent.Name, args); err != nil {
				return 0, vm.runtimeError(instruction, "%s", err.Error())
			}
		} else if len(args) != 0 {
			return 0, vm.runtimeError(instruction, "%s constructor expects no arguments", parent.Name)
		}
		if err := vm.constructAbove(parent, instance, instruction.Line, true); err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		if given {
			instance.SetErrorMessage(message.Value)
		}
		vm.push(runtime.Null{})
		return ip, nil
	}
	candidates := parent.ConstructorIndices
	written := vm.parentTypeBindings(parent, instance)
	known := written
	if len(written) == 0 {
		known = instance.BindingsInClass(vm.moduleName, parent.Name)
	}
	if hasNamed {
		var chosen int64
		candidates = vm.keepBoundFits(candidates, args, names, fromSpread, written)
		if chosen, args, err = vm.selectNamedOrSpread(instruction, plainOverload(parent.Name), candidates, args, names, fromSpread, literalArgs, boundNames(known)); err != nil {
			return 0, err
		}
		literalArgs = nil
		candidates = []int64{chosen}
	}
	var functionIndex int64
	if chosen >= 0 {
		if err := vm.chosenAccepts(instruction, chosen, args, 1); err != nil {
			return 0, err
		}
		functionIndex = chosen
	} else if plan := vm.constructPlanFor(parentIndex); !hasNamed && !instance.HasTypeBindings() && (literalArgs == nil || plan.ctorInertLits) && vm.singleConstructorMatch(plan, args) {
		functionIndex = plan.ctor
	} else if functionIndex, err = vm.selectParentConstructor(instruction, parent.Name, candidates, args, literalArgs, written, known); err != nil {
		return 0, err
	}
	if len(written) > 0 {
		if msg, ok := vm.settleConstructorArgs(functionIndex, args, written); !ok {
			return vm.throwTyped(instruction, ip, "TypeError", msg)
		}
		callBuf = nil
	}
	if err := vm.checkClassConstraints(instruction, parent, known); err != nil {
		return 0, err
	}
	if decorated, ok, err := vm.decoratedConstructor(functionIndex); err != nil {
		return 0, vm.callPropagate(instruction, err)
	} else if ok {
		if err := vm.runDecoratedConstructor(parent, functionIndex, decorated, args, instance, instruction.Line); err != nil {
			return vm.propagateDecoratedCallbackError(instruction, ip, err, vm.curMod.Chunk.Functions[functionIndex].Name)
		}
		instance.LockFields(vm.setOnceOf(parent, instance))
		vm.push(runtime.Null{})
		return ip, nil
	}
	if callBuf == nil {
		callBuf = append([]runtime.Value{instance}, args...)
	}
	vm.pendingTypeBindings = written
	nextIP, lean := vm.enterLeanConstructor(&vm.curMod.Chunk.Functions[functionIndex], callBuf, runtime.Null{}, ip, instruction.Line)
	if !lean {
		nextIP, err = vm.startPrevalidatedFunction(instruction, ip, &vm.curMod.Chunk.Functions[functionIndex], callBuf, runtime.Null{})
	}
	if err == nil && len(parent.ImmutableFields) > 0 && len(vm.frames) > 0 {
		vm.frames[len(vm.frames)-1].immutableFieldsToLock = vm.setOnceOf(parent, instance)
		vm.frames[len(vm.frames)-1].lockInstance = instance
	}
	return nextIP, err
}

func (vm *VM) callParentMethod(instruction Instruction, ip int) (int, error) {
	if len(instruction.Operands) != 3 && len(instruction.Operands) != 4 {
		return 0, vm.fatalError(instruction, "parent method instruction has invalid operands")
	}
	classIndex := instruction.Operands[0]
	nameIndex := instruction.Operands[1]
	argc := int(instruction.Operands[2])
	literalArgs := vm.pendingLiteralArgs
	vm.pendingLiteralArgs = nil
	if nameIndex < 0 || int(nameIndex) >= vm.constantsLen() {
		return 0, vm.runtimeError(instruction, "method name constant out of range")
	}
	name, ok := vm.constantValue(nameIndex).(runtime.String)
	if !ok {
		return 0, vm.runtimeError(instruction, "method name constant must be string")
	}
	if base := len(vm.stack) - argc - 1; base >= 0 && len(instruction.Operands) == 3 && classIndex >= 0 && int(classIndex) < len(vm.curMod.Chunk.Classes) {
		call := plannedCall{instruction: instruction, ip: ip, form: parentForm, name: name.Value, args: vm.stack[base+1:], literals: literalArgs}
		if next, err, ran := vm.plannedClassCall(&call, base); ran {
			return next, err
		}
	}
	instance, args, err := vm.popInstanceAndArgs(instruction, argc)
	if err != nil {
		return 0, err
	}
	if len(instruction.Operands) == 4 {
		chosen := instruction.Operands[3]
		if err := vm.chosenAccepts(instruction, chosen, args, 1); err != nil {
			return 0, err
		}
		return vm.startResolved(instruction, ip, chosen, instance, append([]runtime.Value{instance}, args...), nil)
	}
	return vm.dispatchParentMethod(instruction, ip, classIndex, name, instance, args, literalArgs)
}

// dispatchParentMethod runs name from the parent of classIndex on instance with positional arguments.
func (vm *VM) dispatchParentMethod(instruction Instruction, ip int, classIndex int64, name runtime.String, instance *runtime.Instance, args []runtime.Value, literalArgs []bool) (int, error) {
	types := vm.pendingCallTypeArgs
	vm.pendingCallTypeArgs = nil
	if len(types) > 0 && classIndex >= 0 && int(classIndex) < len(vm.curMod.Chunk.Classes) && !vm.parentOverloadsInOneModule(&vm.curMod.Chunk.Classes[classIndex], name.Value) {
		if parent := vm.curMod.Chunk.Classes[classIndex].ParentIndex; parent >= 0 {
			vm.widenLiteralsForReturn(&vm.curMod.Chunk.Classes[parent], name.Value, false, args, nil, nil, literalArgs, vm.returnSiteOf(instruction))
		}
		call := newOverloadSearch(name.Value, args, make([]string, len(args)), nil, types)
		call.literals = literalArgs
		if _, err := vm.searchParentOverloads(instruction, &vm.curMod.Chunk.Classes[classIndex], instance, call); err != nil {
			return 0, err
		}
		if next, err, ran := vm.runSearched(instruction, ip, call); ran {
			return next, err
		}
	}
	// `parent.method()`: lookup starts at the parent. Search the same-chunk
	// parent chain first; on a miss, hop to a cross-module ancestor (which may
	// sit above same-chunk intermediates, hence crossModuleBoundary).
	if classIndex >= 0 && int(classIndex) < len(vm.curMod.Chunk.Classes) {
		classInfo := &vm.curMod.Chunk.Classes[classIndex]
		if classInfo.ParentIndex >= 0 && int(classInfo.ParentIndex) < len(vm.curMod.Chunk.Classes) {
			parent := &vm.curMod.Chunk.Classes[classInfo.ParentIndex]
			if indices, ok := vm.lookupMethod(parent, name.Value); ok {
				if len(literalArgs) > 0 {
					vm.widenLiteralsForReturn(parent, name.Value, false, args, nil, nil, literalArgs, vm.returnSiteOf(instruction))
					literalArgs = vm.literalTie(parent, indices, overloadCall{name: name.Value, args: args, literals: literalArgs, site: vm.returnSiteOf(instruction)})
				}
				vm.pendingReturn, vm.classLabelHandoff = vm.returnSiteOf(instruction), parent.Name
				result, err, foreign := vm.callForeignOverload(instruction, parent, indices, instance, name.Value, args, literalArgs)
				vm.pendingReturn, vm.classLabelHandoff = returnSite{}, ""
				if foreign {
					if err != nil {
						return 0, vm.callPropagate(instruction, vm.boundaryError(err, int(instruction.Line)))
					}
					vm.push(result)
					return ip, nil
				}
				label := overloadName{class: parent.Name, method: name.Value, kind: overloadReceiver}
				functionIndex, err := vm.selectRuntimeFunctionLiterals(instruction, label, indices, args, 1, literalArgs, receiverTypes{instance}, types)
				if err != nil {
					return 0, err
				}
				if len(types) > 0 {
					vm.pendingTypeBindings = vm.explicitTypeArgBindings(&vm.curMod.Chunk.Functions[functionIndex], types)
				}
				callArgs := append([]runtime.Value{instance}, args...)
				return vm.startResolved(instruction, ip, functionIndex, instance, callArgs, nil)
			}
			vm.pendingReturn, vm.classLabelHandoff = vm.returnSiteOf(instruction), parent.Name
			result, handled, err := vm.callInterfaceDefaultLiterals(parent.Name, instance, name.Value, args, literalArgs)
			vm.pendingReturn, vm.classLabelHandoff = returnSite{}, ""
			if handled {
				if err != nil {
					return 0, vm.callPropagate(instruction, vm.boundaryError(err, int(instruction.Line)))
				}
				vm.push(result)
				return ip, nil
			}
		}
		boundary := classInfo
		if classInfo.ParentIndex >= 0 && int(classInfo.ParentIndex) < len(vm.curMod.Chunk.Classes) {
			boundary = &vm.curMod.Chunk.Classes[classInfo.ParentIndex]
		}
		if module, parentClass, ok := vm.crossModuleBoundary(boundary); ok && vm.moduleLoader != nil {
			if _, err := vm.moduleLoader.LoadModule(module, module); err != nil {
				return 0, vm.runtimeError(instruction, "load parent module %s: %s", module, err.Error())
			}
			vm.literalHandoff, vm.pendingReturn, vm.classLabelHandoff = literalArgs, vm.returnSiteOf(instruction), vm.parentLabel(classInfo)
			previousTypes := vm.typeArgHandoff
			vm.typeArgHandoff = types
			result, err := vm.moduleLoader.CallParentInModule(module, parentClass, name.Value, instance, args, vm)
			vm.literalHandoff, vm.pendingReturn, vm.classLabelHandoff, vm.typeArgHandoff = nil, returnSite{}, "", previousTypes
			if err == nil {
				vm.push(result)
				return ip, nil
			}
			var notFound *runtime.MethodNotFoundError
			if !errors.As(err, &notFound) {
				return 0, vm.callPropagate(instruction, vm.boundaryError(err, int(instruction.Line)))
			}
			return 0, vm.runtimeError(instruction, "unknown parent method %s.%s", vm.parentLabel(classInfo), name.Value)
		}
	}
	parent, _, err := vm.parentClassInfo(instruction, classIndex)
	if err != nil {
		return 0, err
	}
	indices, ok := vm.lookupMethod(parent, name.Value)
	if !ok {
		return 0, vm.runtimeError(instruction, "unknown parent method %s.%s", parent.Name, name.Value)
	}
	functionIndex, err := vm.selectRuntimeFunctionLiterals(instruction, plainOverload(name.Value), indices, args, 1, literalArgs, receiverTypes{instance})
	if err != nil {
		return 0, err
	}
	callArgs := append([]runtime.Value{instance}, args...)
	return vm.startResolved(instruction, ip, functionIndex, instance, callArgs, nil)
}

// callParentNamed runs a cross-module parent constructor or method with named arguments, bound against the parent's signature in its home chunk.
func (vm *VM) callParentNamed(instruction Instruction, ip int) (int, error) {
	constructor := instruction.Op == OpCallParentConstructorNamed
	head := 3
	if constructor {
		head = 2
	}
	if len(instruction.Operands) < head {
		return 0, vm.fatalError(instruction, "named parent call instruction has invalid operands")
	}
	classIndex := instruction.Operands[0]
	argc := int(instruction.Operands[head-1])
	if len(instruction.Operands) != head+argc || classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return 0, vm.fatalError(instruction, "named parent call instruction has invalid operands")
	}
	literalArgs := vm.pendingLiteralArgs
	vm.pendingLiteralArgs = nil
	if !constructor {
		if next, err, ran := vm.plannedParentNamed(instruction, ip, argc, literalArgs); ran {
			return next, err
		}
	}
	types := vm.pendingCallTypeArgs
	vm.pendingCallTypeArgs = nil
	args, names, fromSpread, hasNamed, err := vm.collectSpreadCallArgs(instruction, instruction.Operands[head:], true)
	if err != nil {
		return 0, err
	}
	instance, _, err := vm.popInstanceAndArgs(instruction, 0)
	if err != nil {
		return 0, err
	}
	if !slices.Contains(instruction.Operands[head:], spreadArgMeta) {
		fromSpread = nil
	} else if literalArgs != nil {
		if parent := vm.curMod.Chunk.Classes[classIndex].ParentIndex; parent >= 0 {
			name, err := vm.constantStringAt(instruction, instruction.Operands[1], "method name constant must be string")
			if err != nil {
				return 0, err
			}
			vm.widenLiteralsForReturn(&vm.curMod.Chunk.Classes[parent], name, false, args, names, fromSpread, literalArgs, vm.returnSiteOf(instruction))
		}
		literalArgs = nil
	}
	if !constructor {
		if !hasNamed {
			name, err := vm.constantStringAt(instruction, instruction.Operands[1], "method name constant must be string")
			if err != nil {
				return 0, err
			}
			vm.pendingCallTypeArgs = types
			return vm.dispatchParentMethod(instruction, ip, classIndex, runtime.String{Value: name}, instance, args, literalArgs)
		}
		if slices.Contains(fromSpread, true) || len(types) > 0 {
			name, err := vm.constantStringAt(instruction, instruction.Operands[1], "method name constant must be string")
			if err != nil {
				return 0, err
			}
			if !slices.Contains(fromSpread, true) {
				fromSpread = nil
			}
			if parent := vm.curMod.Chunk.Classes[classIndex].ParentIndex; parent >= 0 && fromSpread == nil {
				vm.widenLiteralsForReturn(&vm.curMod.Chunk.Classes[parent], name, false, args, names, nil, literalArgs, vm.returnSiteOf(instruction))
			}
			call := newOverloadSearch(name, args, names, fromSpread, types)
			call.literals = literalArgs
			handled, err := vm.searchParentOverloads(instruction, &vm.curMod.Chunk.Classes[classIndex], instance, call)
			if err != nil {
				return 0, err
			}
			if next, err, ran := vm.runSearched(instruction, ip, call); ran {
				return next, err
			}
			if handled && fromSpread != nil {
				args, names, fromSpread = call.args, call.names, nil
			}
		}
		if nextIP, err, own := vm.callOwnParentMethodNamed(instruction, ip, instance, args, names, fromSpread, literalArgs); own {
			return nextIP, err
		}
	}
	if vm.moduleLoader == nil {
		return 0, vm.runtimeError(instruction, "cross-module parent call requires a module loader")
	}
	classInfo := &vm.curMod.Chunk.Classes[classIndex]
	var module, parentClass, method string
	if constructor {
		var ok bool
		module, parentClass, ok = splitQualifiedClassName(classInfo.ParentName)
		if !ok {
			return 0, vm.runtimeError(instruction, "cross-module parent name %q is malformed", classInfo.ParentName)
		}
		method = parentClass
	} else {
		boundary := classInfo
		if classInfo.ParentIndex >= 0 && int(classInfo.ParentIndex) < len(vm.curMod.Chunk.Classes) {
			boundary = &vm.curMod.Chunk.Classes[classInfo.ParentIndex]
		}
		name, err := vm.constantStringAt(instruction, instruction.Operands[1], "method name constant must be string")
		if err != nil {
			return 0, err
		}
		method = name
		var ok bool
		module, parentClass, ok = vm.crossModuleBoundary(boundary)
		if !ok {
			return 0, vm.runtimeError(instruction, "unknown parent method %s.%s", vm.parentLabel(classInfo), name)
		}
	}
	if _, err := vm.moduleLoader.LoadModule(module, module); err != nil {
		return 0, vm.runtimeError(instruction, "load parent module %s: %s", module, err.Error())
	}
	vm.literalHandoff, vm.pendingReturn, vm.classLabelHandoff = literalArgs, vm.returnSiteOf(instruction), vm.parentLabel(classInfo)
	result, err := vm.moduleLoader.CallParentInModuleNamed(module, parentClass, method, instance, args, names, fromSpread, vm)
	vm.literalHandoff, vm.pendingReturn, vm.classLabelHandoff = nil, returnSite{}, ""
	var notFound *runtime.MethodNotFoundError
	if !constructor && errors.As(err, &notFound) {
		return 0, vm.runtimeError(instruction, "unknown parent method %s.%s", vm.parentLabel(classInfo), method)
	}
	if err != nil {
		return 0, vm.callPropagate(instruction, vm.boundaryError(err, int(instruction.Line)))
	}
	if constructor {
		vm.lockModuleFields(instance, module, parentClass)
		result = runtime.Null{}
	}
	vm.push(result)
	return ip, nil
}

// parentLabel is the name of the class a parent call in classInfo is written against, for its overload errors.
func (vm *VM) parentLabel(classInfo *ClassInfo) string {
	if classInfo.ParentIndex >= 0 && int(classInfo.ParentIndex) < len(vm.curMod.Chunk.Classes) {
		return vm.curMod.Chunk.Classes[classInfo.ParentIndex].Name
	}
	return bareClassName(classInfo.ParentName)
}

// callOwnParentMethodNamed binds a named parent method call against a parent declared in this chunk; own is false when none declares it.
func (vm *VM) callOwnParentMethodNamed(instruction Instruction, ip int, instance *runtime.Instance, args []runtime.Value, names []string, fromSpread, literals []bool) (nextIP int, err error, own bool) {
	parentIndex := vm.curMod.Chunk.Classes[instruction.Operands[0]].ParentIndex
	if parentIndex < 0 || int(parentIndex) >= len(vm.curMod.Chunk.Classes) {
		return 0, nil, false
	}
	name, err := vm.constantStringAt(instruction, instruction.Operands[1], "method name constant must be string")
	if err != nil {
		return 0, err, true
	}
	parent := &vm.curMod.Chunk.Classes[parentIndex]
	indices, found := vm.lookupMethod(parent, name)
	if !found {
		defer vm.handOffLiterals(literals)()
		vm.pendingReturn, vm.classLabelHandoff = vm.returnSiteOf(instruction), parent.Name
		result, handled, err := vm.callInterfaceDefaultAs(parent.Name, instance, name, args, names)
		vm.pendingReturn, vm.classLabelHandoff = returnSite{}, ""
		if handled && err != nil {
			return 0, vm.callPropagate(instruction, vm.boundaryError(err, int(instruction.Line))), true
		}
		if handled {
			vm.push(result)
		}
		return ip, nil, handled
	}
	if fromSpread == nil {
		vm.widenLiteralsForReturn(parent, name, false, args, names, nil, literals, vm.returnSiteOf(instruction))
		literals = vm.literalTie(parent, indices, overloadCall{name: name, args: args, names: names, literals: literals, site: vm.returnSiteOf(instruction)})
	}
	vm.pendingReturn, vm.classLabelHandoff = vm.returnSiteOf(instruction), parent.Name
	result, foreignErr, foreign := vm.callForeignTakingNamed(parent, indices, instance, name, args, names, fromSpread, literals)
	vm.pendingReturn, vm.classLabelHandoff = returnSite{}, ""
	if foreign {
		if foreignErr != nil {
			return 0, vm.callPropagate(instruction, vm.boundaryError(foreignErr, int(instruction.Line))), true
		}
		vm.push(result)
		return ip, nil, true
	}
	index, ordered, err := vm.selectNamedOrSpread(instruction, overloadName{class: parent.Name, method: name, kind: overloadReceiver}, indices, args, names, fromSpread, literals, receiverTypes{instance})
	if err != nil {
		if result, foreignErr, foreign := vm.callForeignNamedOverload(parent, instance, name, args, names, fromSpread); foreign {
			if foreignErr != nil {
				return 0, vm.callPropagate(instruction, vm.boundaryError(foreignErr, int(instruction.Line))), true
			}
			vm.push(result)
			return ip, nil, true
		}
		return 0, err, true
	}
	nextIP, err = vm.startResolved(instruction, ip, index, instance, append([]runtime.Value{instance}, ordered...), nil)
	return nextIP, err, true
}

// selectNamedOrSpread is selectNamedLiterals for a method, dropping dict-spread names a candidate does not declare when fromSpread is set.
func (vm *VM) selectNamedOrSpread(instruction Instruction, name overloadName, indices []int64, args []runtime.Value, names []string, fromSpread, literals []bool, types typeLookup) (int64, []runtime.Value, error) {
	if slices.Contains(fromSpread, true) {
		return vm.selectSpreadOverload(instruction, name, indices, args, names, fromSpread, 1)
	}
	return vm.selectNamedLiterals(instruction, name, indices, args, names, literals, 1, types)
}

// bindConstructorNames is selectNamedOrSpread for a constructor, which the construction then runs without selecting again.
func (vm *VM) bindConstructorNames(instruction Instruction, name overloadName, indices []int64, args []runtime.Value, names []string, fromSpread, literals []bool, written map[string]string) ([]runtime.Value, error) {
	indices = vm.keepBoundFits(indices, args, names, fromSpread, written)
	index, ordered, err := vm.selectNamedOrSpread(instruction, name, indices, args, names, fromSpread, literals, nil)
	if err == nil {
		vm.chosenOverload = index + 1
	}
	return ordered, err
}

func (vm *VM) popInstanceAndArgs(instruction Instruction, argc int) (*runtime.Instance, []runtime.Value, error) {
	args := make([]runtime.Value, argc)
	for i := argc - 1; i >= 0; i-- {
		value, err := vm.pop()
		if err != nil {
			return nil, nil, vm.callPropagate(instruction, err)
		}
		args[i] = value
	}
	receiver, err := vm.pop()
	if err != nil {
		return nil, nil, vm.callPropagate(instruction, err)
	}
	instance, ok := receiver.(*runtime.Instance)
	if !ok {
		return nil, nil, vm.runtimeError(instruction, "%s is not an instance", receiver.TypeName())
	}
	return instance, args, nil
}

// popInstanceCallBuf pops an instance and its arguments into one slice with the instance first.
func (vm *VM) popInstanceCallBuf(instruction Instruction, argc int) ([]runtime.Value, error) {
	buf := make([]runtime.Value, argc+1)
	for i := argc; i >= 0; i-- {
		value, err := vm.pop()
		if err != nil {
			return nil, vm.callPropagate(instruction, err)
		}
		buf[i] = value
	}
	if _, ok := buf[0].(*runtime.Instance); !ok {
		return nil, vm.runtimeError(instruction, "%s is not an instance", buf[0].TypeName())
	}
	return buf, nil
}

// splitQualifiedClassName separates a `module.path.Class` reference into
// the canonical module path and the class name. Returns ok=false when
// the input has no dot (and therefore isn't qualified).
func splitQualifiedClassName(qualified string) (string, string, bool) {
	dot := strings.LastIndex(qualified, ".")
	if dot < 0 {
		return "", "", false
	}
	return qualified[:dot], qualified[dot+1:], true
}

func bareClassName(name string) string {
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		return name[dot+1:]
	}
	return name
}

// crossModuleBoundary finds the module+class to hop to when a cross-module
// ancestor sits above one or more local intermediates, not just the direct parent.
func (vm *VM) crossModuleBoundary(classInfo *ClassInfo) (string, string, bool) {
	top := classInfo
	for top.ParentIndex >= 0 && int(top.ParentIndex) < len(vm.curMod.Chunk.Classes) {
		top = &vm.curMod.Chunk.Classes[top.ParentIndex]
	}
	if strings.Contains(top.ParentName, ".") {
		return splitQualifiedClassName(top.ParentName)
	}
	return "", "", false
}

func (vm *VM) parentClassInfo(instruction Instruction, classIndex int64) (*ClassInfo, int64, error) {
	if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return nil, -1, vm.runtimeError(instruction, "class index out of range")
	}
	parentIndex := vm.curMod.Chunk.Classes[classIndex].ParentIndex
	if parentIndex < 0 || int(parentIndex) >= len(vm.curMod.Chunk.Classes) {
		return nil, -1, vm.runtimeError(instruction, "%s has no parent class", vm.curMod.Chunk.Classes[classIndex].Name)
	}
	return &vm.curMod.Chunk.Classes[parentIndex], parentIndex, nil
}

func (vm *VM) getStaticValue(instruction Instruction, ip int) (int, error) {
	if len(instruction.Operands) != 2 {
		return 0, vm.fatalError(instruction, "static value instruction has invalid operands")
	}
	classIndex := instruction.Operands[0]
	nameIndex := instruction.Operands[1]
	if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return 0, vm.runtimeError(instruction, "class index out of range")
	}
	if err := vm.classDeclaredError(classIndex); err != nil {
		return 0, vm.runtimeError(instruction, "%s", err.Error())
	}
	name, err := vm.constantStringAt(instruction, nameIndex, "static value name must be string")
	if err != nil {
		return 0, err
	}
	classInfo := &vm.curMod.Chunk.Classes[classIndex]
	if value, found, rerr := vm.resolveStaticMember(classIndex, name); rerr != nil {
		return 0, vm.runtimeError(instruction, "%s", rerr.Error())
	} else if found {
		vm.push(value)
		return ip, nil
	}
	if indices, ok := vm.lookupStaticMethod(classInfo, "__getStatic"); ok {
		functionIndex, err := vm.selectRuntimeFunction(instruction, plainOverload("__getStatic"), indices, []runtime.Value{runtime.String{Value: name}}, 0)
		if err != nil {
			return 0, err
		}
		return vm.startResolved(instruction, ip, functionIndex, nil, []runtime.Value{runtime.String{Value: name}}, nil)
	}
	if module, parent, boundary := vm.crossModuleBoundary(classInfo); boundary && vm.moduleLoader != nil {
		if value, found, err := vm.moduleLoader.CallModuleStaticMethodByName(module, parent, "__getStatic", []runtime.Value{runtime.String{Value: name}}, vm); found {
			if err != nil {
				return vm.propagateModuleError(instruction, ip, err)
			}
			vm.push(value)
			return ip, nil
		}
	}
	return 0, vm.runtimeError(instruction, "unknown static member %s.%s", classInfo.Name, name)
}

// resolveStaticMember resolves a static const/let value or static-method value on classInfo or an ancestor; consts win over methods to match the evaluator's ordering (__getStatic is control flow, left to the caller).
func (vm *VM) resolveStaticMember(classIndex int64, name string) (runtime.Value, bool, error) {
	classInfo := &vm.curMod.Chunk.Classes[classIndex]
	if constIndex, ok := vm.lookupStaticValue(classInfo, name); ok {
		if constIndex < 0 || int(constIndex) >= vm.constantsLen() {
			return nil, false, fmt.Errorf("static value constant out of range")
		}
		return vm.staticValueAt(constIndex), true, nil
	}
	module, parentClass, boundary := vm.crossModuleBoundary(classInfo)
	if boundary && vm.moduleLoader != nil {
		if value, found := vm.moduleStaticValue(module, parentClass, name); found {
			return value, true, nil
		}
	}
	if indices, ok := vm.lookupStaticMethod(classInfo, name); ok {
		return vm.overloadSetStaticValue(vm.staticMethodValue(indices), classIndex, name), true, nil
	}
	if boundary && vm.moduleLoader != nil {
		if value, found := vm.moduleLoader.StaticMethodValueForModuleClass(module, parentClass, name); found {
			return vm.overloadSetStaticValue(value, classIndex, name), true, nil
		}
	}
	return nil, false, nil
}

// staticMethodValue is the value of the first overload; overloadSetStaticValue widens it to the whole set.
func (vm *VM) staticMethodValue(indices []int64) runtime.Value {
	funcIndex := indices[0]
	name := ""
	if int(funcIndex) >= 0 && int(funcIndex) < len(vm.curMod.Chunk.Functions) {
		name = vm.curMod.Chunk.Functions[funcIndex].Name
	}
	if err := vm.ensureCallableDecorators(); err == nil {
		if _, ok := vm.decoratedFuncs[funcIndex]; ok {
			return vm.decoratedStaticValue(funcIndex, name, len(indices) > 1)
		}
	}
	return runtime.BytecodeClosure{FunctionIndex: funcIndex, Name: name, Module: vm.moduleName}
}

// decoratedStaticValue wraps a decorated static method as a callable value that applies the decorator; with a loader each call routes to a fresh home-module worker (goroutine-safe), otherwise it captures this VM.
func (vm *VM) decoratedStaticValue(funcIndex int64, name string, overloaded bool) runtime.Value {
	loader := vm.moduleLoader
	module := vm.moduleName
	identity := runtime.StableFunctionIdentity(fmt.Sprintf("static:%s#%d", module, funcIndex))
	var line, column int
	if !overloaded && int(funcIndex) >= 0 && int(funcIndex) < len(vm.curMod.Chunk.Functions) {
		line, column = int(vm.curMod.Chunk.Functions[funcIndex].DefLine), int(vm.curMod.Chunk.Functions[funcIndex].DefColumn)
	}
	if loader == nil {
		vm.noteEscape()
		return runtime.Function{
			NativeTyped:      vm.typedMethodValue(module, funcIndex, "", nil),
			Identity:         identity,
			Name:             name,
			DefinitionModule: module, DefinitionLine: line, DefinitionColumn: column,
			NativeNamed: func(caller any, args []runtime.Value, names []string) (runtime.Value, error) {
				return vm.invokerOr(caller).CallBoundMethodValue(nil, funcIndex, args, names)
			},
			Native: func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
				res, err, _ := vm.callBoundDecoratedValue(nil, funcIndex, args)
				return res, err
			},
		}
	}
	return runtime.Function{
		NativeTyped:      vm.typedMethodValue(module, funcIndex, "", nil),
		Identity:         identity,
		Name:             name,
		DefinitionModule: module, DefinitionLine: line, DefinitionColumn: column,
		NativeNamed: func(caller any, args []runtime.Value, names []string) (runtime.Value, error) {
			invoker, _ := caller.(*VM)
			return loader.CallModuleMethodValue(module, funcIndex, nil, args, names, invoker)
		},
		Native: func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			return loader.CallModuleMethodValue(module, funcIndex, nil, args, nil, nil)
		},
		BridgeInvoke: func(host any, args []runtime.Value) (runtime.Value, error) {
			return loader.CallModuleMethodValue(module, funcIndex, nil, args, nil, host.(*VM))
		},
	}
}

// StaticMethodValueFast builds a static-method callable value on this module's own VM so the loader can serve a cross-module `Class.staticMethod` value.
func (vm *VM) StaticMethodValueFast(classIndex int64, name string) (runtime.Value, bool) {
	if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return nil, false
	}
	indices, ok := vm.lookupStaticMethod(&vm.curMod.Chunk.Classes[classIndex], name)
	if !ok {
		return nil, false
	}
	return vm.overloadSetStaticValue(vm.staticMethodValue(indices), classIndex, name), true
}

// bindLocalMethod binds a same-chunk instance method to the receiver; an overloaded name selects per call.
func (vm *VM) bindLocalMethod(instance *runtime.Instance, classInfo *ClassInfo, name string) (runtime.Value, bool) {
	value, ok := vm.bindLocalMethodValue(instance, classInfo, name)
	return vm.rebindableMethod(value, instance, name), ok
}

func (vm *VM) bindLocalMethodValue(instance *runtime.Instance, classInfo *ClassInfo, name string) (runtime.Value, bool) {
	indices, ok := vm.lookupMethodShared(classInfo, name)
	if !ok || len(indices) == 0 {
		fn, found := vm.resolveInheritedMethodValue(classInfo, name)
		if !found {
			return nil, false
		}
		return vm.overloadSetMethodValue(vm.bindMethodValueAs(instance, fn.Module, fn.Index, fn.ReceiverClass, name), instance, name), true
	}
	return vm.overloadSetMethodValue(vm.bindMethodValue(instance, vm.moduleName, indices[0], name), instance, name), true
}

// ResolveMethodValue finds className's method or inherited interface default, following parents across modules; a default carries its receiver label.
func (vm *VM) ResolveMethodValue(className, name string) (runtime.BytecodeFunction, bool) {
	classInfo, ok := vm.classInfo(className)
	if !ok {
		return runtime.BytecodeFunction{}, false
	}
	if indices, found := vm.lookupMethod(classInfo, name); found && len(indices) > 0 {
		return runtime.BytecodeFunction{Module: vm.moduleName, Index: indices[0]}, true
	}
	return vm.resolveInheritedMethodValue(classInfo, name)
}

// resolveInheritedMethodValue resolves a name the local chain does not declare: its interface defaults first, then the cross-module parent.
func (vm *VM) resolveInheritedMethodValue(classInfo *ClassInfo, name string) (runtime.BytecodeFunction, bool) {
	if fn, ok := vm.lookupInterfaceFallback(classInfo.Name, strings.ToLower(name)); ok {
		return fn, true
	}
	if module, parent, boundary := vm.crossModuleBoundary(classInfo); boundary && vm.moduleLoader != nil {
		if _, err := vm.moduleLoader.LoadModule(module, module); err == nil {
			return vm.moduleLoader.ResolveMethodValue(module, parent, name, vm)
		}
	}
	return runtime.BytecodeFunction{}, false
}

// hasForeignMagic reports whether a magic accessor for the instance is defined in another chunk, on its class or an ancestor.
func (vm *VM) hasForeignMagic(instance *runtime.Instance, method string) bool {
	if vm.moduleLoader == nil || instance.Class == nil {
		return false
	}
	home, _, ok := vm.moduleLoader.MethodFirstOverload(instance.Class.Module, instance.Class.Name, method)
	if ok {
		return home != vm.moduleName || instance.Class.Module != vm.moduleName
	}
	if instance.Class.Module != vm.moduleName {
		return vm.instanceHasMethod(instance.Class, method)
	}
	return inheritsInterfaceDefault(vm.moduleLoader, &vm.curMod.Chunk, vm.moduleName, instance.Class.Name, method)
}

func (vm *VM) inheritsAcrossModules(classInfo *ClassInfo) bool {
	_, _, boundary := vm.crossModuleBoundary(classInfo)
	return boundary
}

func (vm *VM) callForeignMagic(instruction Instruction, ip int, instance *runtime.Instance, method string, args []runtime.Value, result runtime.Value) (int, error) {
	saved := vm.atImplicitCall(instruction.Line)
	var value runtime.Value
	var err error
	handled := false
	if instance.Class.Module == vm.moduleName {
		value, handled, err = vm.callInterfaceDefaultValue(instance, method, args)
	}
	if !handled {
		if method == "__call" {
			vm.pendingReturn = vm.returnSiteOf(instruction)
			defer func() { vm.pendingReturn = returnSite{} }()
		}
		value, err = vm.moduleLoader.CallModuleMethod(instance.Class.Module, instance.Class.Name, method, instance, vm.moduleCallArgs(args), vm)
	}
	vm.callSiteLine = saved
	if err != nil {
		return vm.propagateModuleError(instruction, ip, err)
	}
	if result == nil {
		result = value
	}
	vm.push(result)
	return ip, nil
}

// isDeclaredForeignField reports whether name is a field declared by the instance's class chain when part of it lives in another chunk.
func (vm *VM) isDeclaredForeignField(instance *runtime.Instance, name string) bool {
	if vm.moduleLoader == nil || instance.Class == nil {
		return false
	}
	for class := instance.Class; class != nil; class = class.Parent {
		resolved, ok := vm.moduleLoader.ClassValueInModule(class.Module, class.Name)
		if !ok {
			continue
		}
		if bc, ok := resolved.(runtime.BytecodeClass); ok {
			for _, field := range bc.Fields {
				if field == name {
					return true
				}
			}
		}
	}
	return false
}

// missingMemberMessage names a static member reached through an instance, else returns fallback.
func (vm *VM) missingMemberMessage(instance *runtime.Instance, name, fallback string, write bool) string {
	for class := instance.Class; class != nil; class = class.Parent {
		chunk := vm.curMod.Chunk
		if class.Module != vm.moduleName {
			if vm.moduleLoader == nil {
				continue
			}
			foreign, ok := vm.moduleLoader.ModuleChunk(class.Module)
			if !ok {
				continue
			}
			chunk = *foreign
		}
		for _, info := range chunk.Classes {
			if !strings.EqualFold(info.Name, class.Name) {
				continue
			}
			if _, ok := info.StaticValues[name]; ok {
				return native.StaticViaInstanceMessage(instance.Class.Name, name, true, write)
			}
			if _, ok := info.StaticMethods[strings.ToLower(name)]; ok {
				return native.StaticViaInstanceMessage(instance.Class.Name, name, false, write)
			}
			break
		}
	}
	return fallback
}

// bindCrossModuleMethod binds an instance method whose class lives in another chunk; an overloaded name selects per call.
func (vm *VM) bindCrossModuleMethod(instance *runtime.Instance, name string) (runtime.Value, bool) {
	value, ok := vm.bindCrossModuleMethodValue(instance, name)
	return vm.rebindableMethod(value, instance, name), ok
}

func (vm *VM) bindCrossModuleMethodValue(instance *runtime.Instance, name string) (runtime.Value, bool) {
	if vm.moduleLoader == nil || instance.Class == nil {
		return nil, false
	}
	module, funcIndex, ok := vm.moduleLoader.MethodFirstOverload(instance.Class.Module, instance.Class.Name, name)
	if !ok {
		fn, found := vm.moduleLoader.ResolveMethodValue(instance.Class.Module, instance.Class.Name, name, vm)
		if !found {
			return nil, false
		}
		return vm.overloadSetMethodValue(vm.bindMethodValueAs(instance, fn.Module, fn.Index, fn.ReceiverClass, name), instance, name), true
	}
	return vm.overloadSetMethodValue(vm.bindMethodValue(instance, module, funcIndex, name), instance, name), true
}

// bindMethodValue wraps a specific method function bound to a receiver as a callable value. With a loader each call routes to a fresh worker (goroutine-safe); without one it captures this VM, so the VM must stay out of the pool.
func (vm *VM) bindMethodValue(instance *runtime.Instance, module string, funcIndex int64, name string) runtime.Value {
	return vm.bindMethodValueAs(instance, module, funcIndex, "", name)
}

// bindMethodValueAs is bindMethodValue whose calls label the function with receiverClass when set.
func (vm *VM) bindMethodValueAs(instance *runtime.Instance, module string, funcIndex int64, receiverClass, name string) runtime.Value {
	loader := vm.moduleLoader
	var metadata *runtime.FunctionMetadata
	if info, ok := vm.functionInfoIn(module, funcIndex); ok {
		metadata = bytecodeFunctionMetadata(bytecodeFunctionFromInfo(info, funcIndex, module, false))
		metadata.Target = "method"
		metadata.Parameters = parameterMetadataFromFunctionInfo(info, 1)
		if instance.Class != nil {
			if vm.memberOverloadCount(instance.Class.Module, instance.Class.Name, name, false) > 1 {
				metadata.DefLine, metadata.DefColumn = 0, 0
				metadata.Overloads = vm.methodOverloadForms(instance.Class.Module, instance.Class.Name, name, false)
			}
		}
	}
	var target *runtime.BoundMethodTarget
	if receiverClass == "" && instance != nil {
		target = &runtime.BoundMethodTarget{Module: module, Index: funcIndex, Instance: instance}
	}
	if loader == nil {
		vm.noteEscape()
		return runtime.Function{
			NativeTyped:  vm.typedMethodValue(module, funcIndex, receiverClass, instance),
			Identity:     runtime.NewFunctionIdentity(),
			Name:         name,
			Metadata:     metadata,
			MethodTarget: target,
			NativeNamed: func(caller any, args []runtime.Value, names []string) (runtime.Value, error) {
				return vm.invokerOr(caller).CallBoundMethodValue(instance, funcIndex, args, names)
			},
			Native: func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
				if res, err, handled := vm.callBoundDecoratedValue(instance, funcIndex, args); handled {
					return res, err
				}
				callArgs := append([]runtime.Value{instance}, args...)
				if task, ok := vm.startAsyncMethod(funcIndex, callArgs); ok {
					return task, nil
				}
				return vm.CallFunctionRaw(funcIndex, callArgs)
			},
		}
	}
	return runtime.Function{
		NativeTyped:  vm.typedMethodValue(module, funcIndex, receiverClass, instance),
		Identity:     runtime.NewFunctionIdentity(),
		Name:         name,
		Metadata:     metadata,
		MethodTarget: target,
		NativeNamed: func(caller any, args []runtime.Value, names []string) (runtime.Value, error) {
			invoker, _ := caller.(*VM)
			return loader.CallModuleMethodValueAs(module, funcIndex, receiverClass, instance, args, names, invoker)
		},
		Native: func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			return loader.CallModuleMethodValueAs(module, funcIndex, receiverClass, instance, args, nil, nil)
		},
		BridgeInvoke: func(host any, args []runtime.Value) (runtime.Value, error) {
			caller := host.(*VM)
			if res, err, handled := caller.callMethodValueInPlace(module, funcIndex, receiverClass, instance, args, nil); handled {
				return res, err
			}
			return loader.CallModuleMethodValueAs(module, funcIndex, receiverClass, instance, args, nil, caller)
		},
	}
}

func (vm *VM) typedMethodValue(module string, index int64, receiverClass string, instance *runtime.Instance) func(any, []runtime.Value, []string, []string) (runtime.Value, error) {
	loader := vm.moduleLoader
	return func(host any, args []runtime.Value, names []string, types []string) (runtime.Value, error) {
		caller := host.(*VM)
		if loader == nil {
			return caller.CallBoundMethodValue(instance, index, args, names, types)
		}
		previous := caller.typeArgHandoff
		caller.typeArgHandoff = types
		defer func() { caller.typeArgHandoff = previous }()
		if res, err, handled := caller.callMethodValueInPlace(module, index, receiverClass, instance, args, names); handled {
			return res, err
		}
		return loader.CallModuleMethodValueAs(module, index, receiverClass, instance, args, names, caller)
	}
}

func (vm *VM) setStaticValue(instruction Instruction, ip int) (int, error) {
	if len(instruction.Operands) != 2 && len(instruction.Operands) != 3 {
		return 0, vm.fatalError(instruction, "static assignment instruction has invalid operands")
	}
	intLiteral := len(instruction.Operands) == 3 && instruction.Operands[2] == setFieldIntLiteral
	classIndex := instruction.Operands[0]
	nameIndex := instruction.Operands[1]
	if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return 0, vm.runtimeError(instruction, "class index out of range")
	}
	if err := vm.classDeclaredError(classIndex); err != nil {
		return 0, vm.runtimeError(instruction, "%s", err.Error())
	}
	name, err := vm.constantStringAt(instruction, nameIndex, "static value name must be string")
	if err != nil {
		return 0, err
	}
	value, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	// Statics live in an overlay keyed by their declared constant-pool
	// index; the pool itself stays immutable so chunks can share it.
	for ci := classIndex; ci >= 0; {
		classInfo := &vm.curMod.Chunk.Classes[ci]
		if constIdx, present := classInfo.StaticValues[name]; present && constIdx >= 0 && int(constIdx) < vm.constantsLen() {
			if len(classInfo.StaticFieldDecorators[name]) > 0 {
				transformed, err := vm.applyFieldDecorators(instruction, &*classInfo, name, value)
				if err != nil {
					return vm.propagateModuleError(instruction, ip, err)
				}
				value = transformed
			}
			if declared := classInfo.StaticTypes[name]; declared != "" {
				if widened, ok := vm.widenIntTo(value, declared); ok {
					value = widened
				}
				spec := vm.typeSpec(declared)
				if !vm.matchValueToTypeSpec(nil, value, spec) || !vm.bindCollection(value, spec, nil, nil) {
					return vm.throwTyped(instruction, ip, "TypeError", vm.fieldMismatchMessage(value, declared, vm.moduleName, classInfo.Name, name))
				}
			}
			vm.writeStaticValue(constIdx, value)
			vm.push(value)
			return ip, nil
		}
		if classInfo.ParentIndex < 0 && strings.Contains(classInfo.ParentName, ".") {
			return vm.setClassStatic(instruction, ip, runtime.BytecodeClass{Name: classInfo.Name, Module: vm.moduleName}, name, value, intLiteral)
		}
		ci = classInfo.ParentIndex
	}
	if indices, ok := vm.lookupStaticMethod(&vm.curMod.Chunk.Classes[classIndex], "__setStatic"); ok {
		functionIndex, err := vm.selectRuntimeFunction(instruction, plainOverload("__setStatic"), indices, []runtime.Value{runtime.String{Value: name}, value}, 0)
		if err != nil {
			return 0, err
		}
		return vm.startResolved(instruction, ip, functionIndex, nil, []runtime.Value{runtime.String{Value: name}, value}, nil)
	}
	return 0, vm.runtimeError(instruction, "unknown static member %s.%s", vm.curMod.Chunk.Classes[classIndex].Name, name)
}

func (vm *VM) callStaticMethod(instruction Instruction, ip int) (int, error) {
	if len(instruction.Operands) != 3 && len(instruction.Operands) != 4 {
		return 0, vm.fatalError(instruction, "static method instruction has invalid operands")
	}
	classIndex := instruction.Operands[0]
	nameIndex := instruction.Operands[1]
	argc := int(instruction.Operands[2])
	if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return 0, vm.runtimeError(instruction, "class index out of range")
	}
	if err := vm.classDeclaredError(classIndex); err != nil {
		return 0, vm.runtimeError(instruction, "%s", err.Error())
	}
	name, err := vm.constantStringAt(instruction, nameIndex, "static method name must be string")
	if err != nil {
		return 0, err
	}
	if base := len(vm.stack) - argc; base >= 0 && len(instruction.Operands) == 3 && vm.chosenOverload == 0 {
		call := plannedCall{instruction: instruction, ip: ip, form: staticForm, name: name, args: vm.stack[base:], literals: vm.pendingLiteralArgs}
		if next, err, ran := vm.plannedClassCall(&call, base); ran {
			return next, err
		}
	}
	args := make([]runtime.Value, argc)
	for i := argc - 1; i >= 0; i-- {
		value, err := vm.pop()
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		args[i] = value
	}
	if len(instruction.Operands) == 4 {
		if err := vm.chosenAccepts(instruction, instruction.Operands[3], args, 0); err != nil {
			return 0, err
		}
		vm.chosenOverload = instruction.Operands[3] + 1
	}
	return vm.callStaticMethodWithArgs(instruction, ip, classIndex, name, args)
}

// callResolvedStatic enters a static method whose single overload the compiler chose.
func (vm *VM) callResolvedStatic(instruction *Instruction, ip int) (int, error) {
	ops := instruction.Operands
	argc := int(ops[2])
	base := len(vm.stack) - argc
	if base < 0 || vm.pendingCallTypeArgs != nil {
		return vm.callStaticMethod(Instruction{Op: OpCallStaticMethod, Operands: ops[:3], Line: instruction.Line, Column: instruction.Column}, ip)
	}
	if err := vm.classDeclaredError(ops[0]); err != nil {
		return 0, vm.runtimeError(*instruction, "%s", err.Error())
	}
	vm.pendingTypeBindings = nil
	stackArgs := vm.stack[base:]
	vm.stack = vm.stack[:base]
	return vm.startStackArgs(*instruction, ip, &vm.curMod.Chunk.Functions[ops[3]], stackArgs)
}

func (vm *VM) callStaticMethodSpread(instruction Instruction, ip int) (int, error) {
	defer func() { vm.pendingCallTypeArgs = nil }()
	if len(instruction.Operands) < 3 {
		return 0, vm.fatalError(instruction, "static method spread instruction has invalid operands")
	}
	classIndex := instruction.Operands[0]
	nameIndex := instruction.Operands[1]
	argc := int(instruction.Operands[2])
	if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return 0, vm.runtimeError(instruction, "class index out of range")
	}
	if err := vm.classDeclaredError(classIndex); err != nil {
		return 0, vm.runtimeError(instruction, "%s", err.Error())
	}
	if len(instruction.Operands) != 3+argc {
		return 0, vm.runtimeError(instruction, "static method spread argument metadata mismatch")
	}
	name, err := vm.constantStringAt(instruction, nameIndex, "static method name must be string")
	if err != nil {
		return 0, err
	}
	if next, err, ran := vm.plannedStaticSpread(instruction, ip, name, argc); ran {
		return next, err
	}
	args, names, fromSpread, hasNamed, err := vm.collectSpreadCallArgs(instruction, instruction.Operands[3:], true)
	if err != nil {
		return 0, err
	}
	if literals := vm.takeLiterals(); literals != nil {
		vm.widenLiteralsForReturn(&vm.curMod.Chunk.Classes[classIndex], name, true, args, names, fromSpread, literals, vm.returnSiteOf(instruction))
	}
	if hasNamed && slices.Contains(fromSpread, true) {
		call := newOverloadSearch(name, args, names, fromSpread, vm.pendingCallTypeArgs)
		handled, err := vm.searchOverloads(instruction, runtime.BytecodeClass{Module: vm.moduleName, Name: vm.curMod.Chunk.Classes[classIndex].Name, Index: classIndex}, call)
		if err != nil {
			return 0, err
		}
		if next, err, ran := vm.runSearched(instruction, ip, call); ran {
			return next, err
		}
		if handled {
			args, names, fromSpread = call.args, call.names, make([]bool, len(call.args))
			hasNamed = hasNamedArgument(names)
		}
	}
	if indices, found := vm.lookupStaticMethod(&vm.curMod.Chunk.Classes[classIndex], name); hasNamed && found && vm.foreignTakesNamed(&vm.curMod.Chunk.Classes[classIndex], indices, name, true, args, names, nil, nil) {
		classInfo := &vm.curMod.Chunk.Classes[classIndex]
		module, parentClass, _ := vm.crossModuleBoundary(classInfo)
		vm.pendingReturn = vm.returnSiteOf(instruction)
		result, _, cerr := vm.callInheritedStatic(module, parentClass, name, classInfo.Name, args, names)
		vm.pendingReturn = returnSite{}
		if cerr != nil {
			return vm.propagateModuleError(instruction, ip, cerr)
		}
		vm.push(result)
		return ip, nil
	} else if hasNamed && found && len(indices) > 1 {
		var index int64
		if index, args, err = vm.selectSpreadOverload(instruction, staticOverload(vm.curMod.Chunk.Classes[classIndex].Name, name), indices, args, names, fromSpread, 0); err != nil {
			return 0, err
		}
		vm.chosenOverload = index + 1
	} else if hasNamed {
		indices, found := vm.lookupStaticMethod(&vm.curMod.Chunk.Classes[classIndex], name)
		if !found && len(vm.OverloadSignatures(vm.curMod.Chunk.Classes[classIndex].Name, "__callStatic", true)) > 0 {
			return vm.callStaticMagic(instruction, ip, classIndex, name, args, names)
		}
		if module, parentClass, boundary := vm.crossModuleBoundary(&vm.curMod.Chunk.Classes[classIndex]); !found && boundary && vm.moduleLoader != nil {
			vm.pendingReturn = vm.returnSiteOf(instruction)
			result, known, cerr := vm.callInheritedStatic(module, parentClass, name, vm.curMod.Chunk.Classes[classIndex].Name, args, names)
			vm.pendingReturn = returnSite{}
			if known && cerr != nil {
				return vm.propagateModuleError(instruction, ip, cerr)
			}
			if known {
				vm.push(result)
				return ip, nil
			}
		}
		if !found || len(indices) != 1 {
			return 0, vm.runtimeError(instruction, "cannot use named arguments with spread on static method %s.%s", vm.curMod.Chunk.Classes[classIndex].Name, name)
		}
		fn := vm.curMod.Chunk.Functions[indices[0]]
		fa, fnames := dropUnknownSpreadNames(args, names, fromSpread, fn.ParamNames)
		args, err = vm.orderRuntimeArguments(instruction, &fn, fa, fnames, 0)
		if err != nil {
			return 0, err
		}
	}
	return vm.callStaticMethodWithArgs(instruction, ip, classIndex, name, args)
}

func (vm *VM) callStaticMethodWithArgs(instruction Instruction, ip int, classIndex int64, name string, args []runtime.Value) (int, error) {
	if vm.curMod.Chunk.ExpectedReturns == nil {
		return vm.dispatchStaticCall(instruction, ip, classIndex, name, args)
	}
	vm.pendingReturn = vm.returnSiteOf(instruction)
	next, err := vm.dispatchStaticCall(instruction, ip, classIndex, name, args)
	vm.pendingReturn = returnSite{}
	return next, err
}

func (vm *VM) dispatchStaticCall(instruction Instruction, ip int, classIndex int64, name string, args []runtime.Value) (int, error) {
	types := vm.pendingCallTypeArgs
	vm.pendingCallTypeArgs = nil
	literals := vm.pendingLiteralArgs
	vm.pendingLiteralArgs = nil
	if chosen := vm.chosenOverload; chosen > 0 {
		vm.chosenOverload = 0
		return vm.startStaticFunction(instruction, ip, chosen-1, args, types)
	}
	label := vm.curMod.Chunk.Classes[classIndex].Name
	if len(types) > 0 {
		vm.widenLiteralsForReturn(&vm.curMod.Chunk.Classes[classIndex], name, true, args, nil, nil, literals, vm.returnSiteOf(instruction))
		if next, err, ran := vm.callWithWrittenTypes(instruction, ip, runtime.BytecodeClass{Module: vm.moduleName, Name: label, Index: classIndex}, name, args, nil, types, literals); ran {
			return next, err
		}
	}
	indices, ok := vm.lookupStaticMethod(&vm.curMod.Chunk.Classes[classIndex], name)
	if !ok {
		// Same-chunk walk exhausted: the static method may live on a cross-module ancestor.
		if module, parentClass, boundary := vm.crossModuleBoundary(&vm.curMod.Chunk.Classes[classIndex]); boundary && vm.moduleLoader != nil {
			restore := vm.handOffLiterals(literals)
			previousTypes := vm.typeArgHandoff
			vm.typeArgHandoff = types
			result, found, err := vm.callInheritedStatic(module, parentClass, name, label, args, nil)
			vm.typeArgHandoff = previousTypes
			restore()
			if found {
				if err != nil {
					return vm.propagateModuleError(instruction, ip, err)
				}
				vm.push(result)
				return ip, nil
			}
		}
		return vm.callStaticMagic(instruction, ip, classIndex, name, args, nil)
	}
	if len(literals) > 0 {
		vm.widenLiteralsForReturn(&vm.curMod.Chunk.Classes[classIndex], name, true, args, nil, nil, literals, vm.returnSiteOf(instruction))
		literals = vm.literalTie(&vm.curMod.Chunk.Classes[classIndex], indices, overloadCall{name: name, static: true, args: args, literals: literals, site: vm.returnSiteOf(instruction)})
	}
	if module, parentClass, outcome := vm.foreignOverloadOwner(&vm.curMod.Chunk.Classes[classIndex], indices, name, true, args, literals, vm.returnSiteOf(instruction)); outcome == foreignRun {
		restore := vm.handOffLiterals(literals)
		result, found, err := vm.callInheritedStatic(module, parentClass, name, label, args, nil)
		restore()
		if found {
			if err != nil {
				return vm.propagateModuleError(instruction, ip, err)
			}
			vm.push(result)
			return ip, nil
		}
	} else if outcome == foreignNoMatch {
		return 0, vm.runtimeError(instruction, "no matching overload for %s", vm.receiverOverloadLabel(label, name, indices))
	}
	functionIndex, err := vm.selectRuntimeFunctionLiterals(instruction, staticOverload(vm.curMod.Chunk.Classes[classIndex].Name, name), indices, args, 0, literals, nil, types)
	if err != nil {
		return 0, err
	}
	return vm.startStaticFunction(instruction, ip, functionIndex, args, types)
}

// startStaticFunction enters the static method chosen for a call, through its decorators.
func (vm *VM) startStaticFunction(instruction Instruction, ip int, functionIndex int64, args []runtime.Value, types []string) (int, error) {
	vm.pendingTypeBindings = vm.explicitTypeArgBindings(&vm.curMod.Chunk.Functions[functionIndex], types)
	if decorated, ok := vm.decoratedFunc(functionIndex); ok {
		if vm.curMod.Chunk.Functions[functionIndex].Async && !vm.syncMode {
			vm.push(vm.startDecoratedAsync(decorated, args, nil, functionIndex, vm.curMod.Chunk.Functions[functionIndex].Name))
			return ip, nil
		}
		result, err := vm.callDecoratedInline(decorated, args, vm.curMod.Chunk.Functions[functionIndex].Async, vm.curMod.Chunk.Functions[functionIndex].Name)
		if err != nil {
			return vm.propagateDecoratedCallbackError(instruction, ip, err, vm.curMod.Chunk.Functions[functionIndex].Name)
		}
		vm.push(result)
		return ip, nil
	}
	if task, ok := vm.startAsyncMethod(functionIndex, args); ok {
		vm.push(task)
		return ip, nil
	}
	if vm.curMod.Chunk.Functions[functionIndex].IsGenerator && !vm.generatorExecution {
		vm.push(vm.lazyGenerator(functionIndex, args))
		return ip, nil
	}
	return vm.startPrevalidatedFunction(instruction, ip, &vm.curMod.Chunk.Functions[functionIndex], args, nil)
}

// inheritForwardedBindings gives the frame the bindings that the decorated method owning the receiver sees.
func (vm *VM) inheritForwardedBindings(instance *runtime.Instance) {
	if instance.HasTypeScopes() {
		vm.inheritTypeBindings(vm.forwardedBindings(instance))
	} else {
		vm.inheritTypeBindings(instance.TypeBindings)
	}
}

func (vm *VM) forwardedBindings(instance *runtime.Instance) map[string]string {
	method := vm.forwardOwner
	if method.module != vm.moduleName || method.index < 0 {
		return instance.TypeBindings
	}
	return vm.instanceBindingsFor(&vm.curMod.Chunk.Functions[method.index], instance)
}

func (vm *VM) inheritTypeBindings(bindings map[string]string) {
	if len(bindings) == 0 || len(vm.frames) == 0 {
		return
	}
	frame := &vm.frames[len(vm.frames)-1]
	if frame.typeBindings == nil {
		frame.typeBindings = map[string]string{}
	}
	for name, typeName := range bindings {
		if _, exists := frame.typeBindings[name]; !exists {
			frame.typeBindings[name] = typeName
		}
	}
}

// explicitTypeArgBindings zips positional `<TypeArgs>` against a callee's declared type parameters, resolving each name through the caller's frame bindings.
func (vm *VM) explicitTypeArgBindings(fn *FunctionInfo, typeArgs []string) map[string]string {
	if len(typeArgs) == 0 || len(fn.TypeParameters) == 0 {
		return nil
	}
	bindings := map[string]string{}
	for i, name := range typeArgs {
		if i >= len(fn.TypeParameters) {
			break
		}
		bindings[fn.TypeParameters[i]] = vm.resolveFrameTypeName(name)
	}
	return bindings
}

// resolveFrameTypeName maps an explicit type argument that names an enclosing generic scope's type parameter to its concrete binding (e.g. `Box<T>` inside `wrap<T>` where T is bound to string); a concrete type name passes through unchanged.
func (vm *VM) resolveFrameTypeName(name string) string {
	if len(vm.frames) == 0 {
		return vm.canonicalTypeName(name)
	}
	if bound, ok := vm.frames[len(vm.frames)-1].typeBindings[name]; ok {
		return bound
	}
	bindings := vm.frames[len(vm.frames)-1].typeBindings
	if len(bindings) > 0 && strings.ContainsAny(name, "<|&?[") {
		// Bound names are already canonical; only the written ones resolve here.
		if ref, err := parser.ParseTypeRef(vm.canonicalUnboundName(name, bindings)); err == nil {
			return typealias.Expand(ref, func(key string) (string, bool) { value, ok := bindings[key]; return value, ok }).String()
		}
	}
	return vm.canonicalNameBeside(name, vm.frameTypeParams())
}

// resolveBoundFrameTypeName reports false for an in-scope type parameter that has no binding.
func (vm *VM) resolveBoundFrameTypeName(name string) (string, bool) {
	if len(vm.frames) == 0 {
		return vm.canonicalTypeName(name), true
	}
	frame := &vm.frames[len(vm.frames)-1]
	if bound, ok := frame.typeBindings[name]; ok {
		return bound, true
	}
	if frame.meta == nil {
		return vm.canonicalTypeName(name), true
	}
	return vm.resolveFrameTypeName(name), !frame.meta.typeParams[strings.ToLower(name)]
}

// classInfo points into the chunk's shared class table; callers must not mutate through it.
func (vm *VM) classInfo(name string) (*ClassInfo, bool) {
	if cached, ok := vm.classInfoNameCache[name]; ok {
		return cached, true
	}
	index, ok := vm.curMod.classIndex[strings.ToLower(name)]
	if !ok || index < 0 || index >= len(vm.curMod.Chunk.Classes) {
		return nil, false
	}
	info := &vm.curMod.Chunk.Classes[index]
	if vm.classInfoNameCache == nil {
		vm.classInfoNameCache = make(map[string]*ClassInfo, 8)
	}
	vm.classInfoNameCache[name] = info
	return info, true
}

// staticValueAt resolves a static member: an isolated request's copy first, then the chunk's shared overlay, then the declared constant.
func (vm *VM) staticValueAt(constIdx int64) runtime.Value {
	if vm.isolationScope != nil {
		return vm.chunk.StaticValueIn(constIdx, vm.isolationScope)
	}
	if meta := vm.chunk.sharedMeta; meta != nil {
		meta.staticMu.RLock()
		v, ok := meta.staticOverlay[constIdx]
		meta.staticMu.RUnlock()
		if ok {
			return v
		}
	}
	return vm.constantValue(constIdx)
}

func (vm *VM) writeStaticValue(constIdx int64, value runtime.Value) {
	vm.chunk.WriteStaticValueIn(constIdx, value, vm.isolationScope)
}

func (vm *VM) lookupMethod(classInfo *ClassInfo, name string) ([]int64, bool) {
	return vm.lookupMethodLower(classInfo, strings.ToLower(name))
}

// lookupMethodShared skips the VM's lookup cache, so isolated requests can bind methods through one VM at once.
func (vm *VM) lookupMethodShared(classInfo *ClassInfo, name string) ([]int64, bool) {
	return vm.lookupMethodLowerUncached(classInfo, strings.ToLower(name))
}

// lookupMethodLower is the cache-friendly entry point: callers that
// already have the lowercased method name pass it directly so the
// dispatch loop avoids repeated strings.ToLower(...) on every call.
// A single-slot cache short-circuits repeated lookups on the same
// (class, method) pair (the common hot-loop case).
func (vm *VM) lookupMethodLower(classInfo *ClassInfo, lowered string) ([]int64, bool) {
	if vm.methodLookupValid && vm.methodLookupName == lowered && vm.methodLookupClass == classInfo.Name {
		return vm.methodLookupIndices, true
	}
	indices, ok := vm.lookupMethodLowerUncached(classInfo, lowered)
	if ok {
		vm.methodLookupClass = classInfo.Name
		vm.methodLookupName = lowered
		vm.methodLookupIndices = indices
		vm.methodLookupValid = true
	}
	return indices, ok
}

func (vm *VM) lookupMethodLowerUncached(classInfo *ClassInfo, lowered string) ([]int64, bool) {
	if indices, ok := classInfo.Methods[lowered]; ok {
		if merged, ok := vm.inheritedOverloadSet(classInfo, lowered, false); ok {
			return merged, true
		}
		return indices, true
	}
	if classInfo.ParentIndex >= 0 && int(classInfo.ParentIndex) < len(vm.curMod.Chunk.Classes) {
		return vm.lookupMethodLowerUncached(&vm.curMod.Chunk.Classes[classInfo.ParentIndex], lowered)
	}
	return nil, false
}

type crossModuleDefault struct {
	module string
	index  int64
	// overloads holds every overload's index when the default is overloaded; index is the first.
	overloads []int64
}

type extraField struct {
	name string
	typ  string
	// check is typ resolved in the interface's module.
	check string
	// shown is typ with its aliases expanded, as a message names it.
	shown string
}

// foreignInterfaceFields walks every implemented interface chain, applying the duplicate-field rule across it, and returns the fields declared in other modules, which the compiler could not inject.
func (vm *VM) foreignInterfaceFields(classInfo *ClassInfo) ([]extraField, error) {
	extras, _, err := vm.interfaceFields(vm.moduleName, classInfo)
	return extras, err
}

// interfaceFields is foreignInterfaceFields plus the rank of every interface field, local or foreign, by lowercase name.
func (vm *VM) interfaceFields(classModule string, classInfo *ClassInfo) ([]extraField, map[string]int, error) {
	if vm.moduleLoader == nil || len(classInfo.Implements) == 0 {
		return nil, nil, nil
	}
	own := map[string]bool{}
	injected := map[string]bool{}
	for i, name := range classInfo.FieldNames {
		if int64(i) < classInfo.OwnFieldCount {
			own[strings.ToLower(name)] = true
		} else {
			injected[strings.ToLower(name)] = true
		}
	}
	sources := map[string]runtime.InterfaceFieldSource{}
	order := map[string]int{}
	visited := map[string]bool{}
	entered := map[string]bool{}
	var extras []extraField
	var walk func(module, name string, local bool, bind func(params []string) runtime.InterfaceArguments) error
	walk = func(module, name string, local bool, bind func(params []string) runtime.InterfaceArguments) error {
		key := strings.ToLower(module + "." + name)
		if entered[key] {
			return nil
		}
		var info InterfaceInfo
		var found bool
		if local && module == vm.moduleName {
			info, found = vm.localInterface(name)
		} else {
			info, found = vm.remoteInterface(module, name)
		}
		if !found {
			return nil
		}
		args := bind(info.TypeParameters)
		use := key + "<" + args.Key(info.TypeParameters)
		if visited[use] {
			return nil
		}
		visited[use], entered[key] = true, true
		defer delete(entered, key)
		for i, field := range info.Fields {
			lower := strings.ToLower(field)
			if own[lower] {
				continue
			}
			typ := ""
			if i < len(info.FieldTypes) {
				typ = info.FieldTypes[i]
			}
			typ, bound := runtime.BindTypeName(typ, args.Shown)
			check, shown := vm.interfaceFieldType(module, info, i, typ)
			check, _ = runtime.BindTypeName(check, args.Check)
			shown, _ = runtime.BindTypeName(shown, args.Shown)
			source := runtime.InterfaceFieldSource{Interface: info.Name, Type: typ, Check: check, Bound: bound}
			if prev, seen := sources[lower]; seen {
				if !prev.Agrees(source) {
					return fmt.Errorf("class %s inherits field %s from %s (%s) and %s (%s) with conflicting types", classInfo.Name, field, prev.Interface, prev.Type, source.Interface, source.Type)
				}
				continue
			}
			order[lower] = len(sources)
			sources[lower] = source
			if !local && !injected[lower] {
				extras = append(extras, extraField{name: field, typ: typ, check: check, shown: shown})
			}
		}
		for i, parent := range info.Parents {
			bindParent := func(params []string) runtime.InterfaceArguments {
				if len(params) == 0 {
					return runtime.InterfaceArguments{}
				}
				check, shown := vm.clauseArguments(module, info.ParentArguments, i, info.TypeParameters)
				return args.Bind(params, check, shown, info.TypeParameters)
			}
			parentModule, parentName, qualified := splitQualifiedClassName(parent)
			if !qualified {
				parentModule, parentName = module, parent
			}
			if err := walk(parentModule, parentName, local && !qualified, bindParent); err != nil {
				return err
			}
		}
		return nil
	}
	for i, ref := range classInfo.Implements {
		bind := func(params []string) runtime.InterfaceArguments {
			if len(params) == 0 {
				return runtime.InterfaceArguments{}
			}
			check, shown := vm.clauseArguments(classModule, classInfo.ImplementsArguments, i, classInfo.TypeParameters)
			return runtime.InterfaceArguments{}.Bind(params, check, shown, nil)
		}
		module, name, qualified := splitQualifiedClassName(ref)
		if !qualified {
			module, name = classModule, ref
		}
		if err := walk(module, name, !qualified, bind); err != nil {
			return nil, nil, err
		}
	}
	return extras, order, nil
}

// Walks the parent chain so a subclass inherits an ancestor's interface default; the function is labelled with the implementing class.
func (vm *VM) lookupInterfaceFallback(className, methodName string) (runtime.BytecodeFunction, bool) {
	fn, _, ok := vm.lookupInterfaceFallbackOverloads(className, methodName)
	return fn, ok
}

// lookupInterfaceFallbackOverloads is lookupInterfaceFallback also returning every overload's index when the default is overloaded.
func (vm *VM) lookupInterfaceFallbackOverloads(className, methodName string) (runtime.BytecodeFunction, []int64, bool) {
	idx, ok := vm.curMod.classIndex[strings.ToLower(className)]
	if !ok {
		return runtime.BytecodeFunction{}, nil, false
	}
	for ci := int64(idx); ci >= 0 && int(ci) < len(vm.curMod.Chunk.Classes); ci = vm.curMod.Chunk.Classes[ci].ParentIndex {
		if fallback, ok := vm.interfaceFallbacks[ci][methodName]; ok {
			return runtime.BytecodeFunction{Module: fallback.module, Index: fallback.index, ReceiverClass: vm.curMod.Chunk.Classes[ci].Name}, fallback.overloads, true
		}
	}
	return runtime.BytecodeFunction{}, nil, false
}

// LabelFunction makes index's frames and errors name class instead of the declaring interface until the returned restore runs.
func (vm *VM) LabelFunction(index int64, class string) (restore func()) {
	if class == "" || index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
		return func() {}
	}
	return vm.labelFunctionName(vm.curMod.Chunk.Functions[index].Name, class)
}

func (vm *VM) labelFunctionName(name, class string) (restore func()) {
	label := class + name[strings.LastIndexByte(name, '.'):]
	previous, had := vm.frameLabels[name]
	if vm.frameLabels == nil {
		vm.frameLabels = map[string]string{}
	}
	vm.frameLabels[name] = label
	return func() {
		if had {
			vm.frameLabels[name] = previous
			return
		}
		delete(vm.frameLabels, name)
		if len(vm.frameLabels) == 0 {
			vm.frameLabels = nil
		}
	}
}

func (vm *VM) displayFunctionName(name string) string {
	if vm.frameLabels != nil {
		if label, ok := vm.frameLabels[name]; ok {
			return label
		}
	}
	return name
}

func (vm *VM) callInterfaceDefault(instruction Instruction, ip int, instance *runtime.Instance, methodName string, args []runtime.Value, literals []bool) (int, error, bool) {
	result, handled, err := vm.callInterfaceDefaultLiterals(instance.Class.Name, instance, methodName, args, literals)
	if !handled {
		return 0, nil, false
	}
	if err != nil {
		return vm.propagateModuleErrorReturn(instruction, ip, err)
	}
	vm.push(result)
	return ip, nil, true
}

// callInterfaceDefaultValue invokes an interface default method and returns
// its value (the value-returning twin of callInterfaceDefault, for callers
// outside the method-call opcode flow such as the `in` operator).
func (vm *VM) callInterfaceDefaultValue(instance *runtime.Instance, methodName string, args []runtime.Value) (runtime.Value, bool, error) {
	return vm.callInterfaceDefaultAs(instance.Class.Name, instance, methodName, args, nil)
}

// callInterfaceDefaultAs calls the interface default className's local chain inherits for methodName, binding names when given.
func (vm *VM) callInterfaceDefaultAs(className string, instance *runtime.Instance, methodName string, args []runtime.Value, names []string) (runtime.Value, bool, error) {
	fn, overloads, ok := vm.lookupInterfaceFallbackOverloads(className, strings.ToLower(methodName))
	if !ok || vm.moduleLoader == nil {
		return nil, false, nil
	}
	if len(overloads) > 1 {
		result, err := vm.moduleLoader.CallModuleReceiverOverloaded(fn.Module, overloads, fn.ReceiverClass, methodName, instance, args, names, vm)
		return result, true, err
	}
	if len(names) > 0 {
		result, err := vm.moduleLoader.CallModuleMethodValueAs(fn.Module, fn.Index, fn.ReceiverClass, instance, args, names, vm)
		return result, true, err
	}
	result, err := vm.moduleLoader.CallModuleFunction(fn, append([]runtime.Value{instance}, args...), vm)
	return result, true, err
}

// callInterfaceDefaultLiterals is callInterfaceDefaultAs for a positional call carrying an int-literal mask.
func (vm *VM) callInterfaceDefaultLiterals(className string, instance *runtime.Instance, methodName string, args []runtime.Value, literals []bool) (runtime.Value, bool, error) {
	if literals == nil {
		return vm.callInterfaceDefaultAs(className, instance, methodName, args, nil)
	}
	fn, overloads, ok := vm.lookupInterfaceFallbackOverloads(className, strings.ToLower(methodName))
	if !ok || vm.moduleLoader == nil {
		return nil, false, nil
	}
	if len(overloads) > 1 {
		defer vm.handOffLiterals(literals)()
		result, err := vm.moduleLoader.CallModuleReceiverOverloaded(fn.Module, overloads, fn.ReceiverClass, methodName, instance, args, nil, vm)
		return result, true, err
	}
	// The default receives the receiver as its first argument, so the mask shifts by one.
	defer vm.handOffLiterals(append([]bool{false}, literals...))()
	result, err := vm.moduleLoader.CallModuleFunction(fn, append([]runtime.Value{instance}, args...), vm)
	return result, true, err
}

func (vm *VM) propagateModuleErrorReturn(instruction Instruction, ip int, err error) (int, error, bool) {
	nextIP, perr := vm.propagateModuleError(instruction, ip, err)
	return nextIP, perr, true
}

func (vm *VM) resolveCrossModuleInterfaceMembers(instruction Instruction, classIndex int64, classInfo *ClassInfo) error {
	if len(classInfo.Implements) == 0 {
		return nil
	}
	extras, err := vm.foreignInterfaceFields(classInfo)
	if err != nil {
		return vm.runtimeError(instruction, "%s", err.Error())
	}
	chosen := map[string]remoteInterfaceDefault{}
	for _, ifaceRef := range classInfo.Implements {
		module, name, ok := splitQualifiedClassName(ifaceRef)
		var candidates []remoteInterfaceDefault
		if ok {
			iface, found := vm.remoteInterface(module, name)
			if !found {
				continue
			}
			candidates = vm.remoteInterfaceDefaults(module, iface, map[string]bool{})
		} else if local, found := vm.localInterface(ifaceRef); found {
			candidates = vm.localInterfaceRemoteDefaults(local, map[string]bool{})
		}
		for _, candidate := range candidates {
			if _, exists := classInfo.Methods[candidate.method]; exists {
				continue
			}
			if existing, seen := chosen[candidate.method]; seen && existing.owner != candidate.owner {
				if vm.remoteInterfaceExtends(existing.owner, candidate.owner, map[string]bool{}) {
					continue
				}
				if !vm.remoteInterfaceExtends(candidate.owner, existing.owner, map[string]bool{}) {
					return vm.runtimeError(instruction, "class %s inherits multiple defaults for %s from %s and %s; class must override", classInfo.Name, vm.defaultMethodName(candidate.def, candidate.method), bareTypeName(existing.owner), bareTypeName(candidate.owner))
				}
			}
			chosen[candidate.method] = candidate
		}
	}
	vm.decoratorMu.Lock()
	defer vm.decoratorMu.Unlock()
	vm.decoratorSnapshot, vm.ifaceSnapshot = nil, nil
	vm.unshareCallMaps()
	vm.interfaceExtraFields[classIndex] = extras
	for method, candidate := range chosen {
		if vm.interfaceFallbacks[classIndex] == nil {
			vm.interfaceFallbacks[classIndex] = map[string]crossModuleDefault{}
		}
		vm.interfaceFallbacks[classIndex][method] = candidate.def
	}
	return nil
}

func (vm *VM) checkCrossModuleLinkKinds(instruction Instruction, classInfo *ClassInfo) error {
	if vm.moduleLoader == nil {
		return nil
	}
	if classInfo.ParentIndex < 0 && classInfo.WrittenParent != "" {
		if module, name, ok := splitQualifiedClassName(classInfo.ParentName); ok {
			if vm.hiddenInModule(module, name) {
				return vm.runtimeError(instruction, "parent class %q is not declared", classInfo.WrittenParent)
			}
			if _, isIface := vm.remoteInterface(module, name); isIface {
				if _, isClass := vm.moduleLoader.ClassValueInModule(module, name); !isClass {
					return vm.runtimeError(instruction, "%q is not a class", classInfo.WrittenParent)
				}
			}
		}
	}
	for i, ref := range classInfo.Implements {
		module, name, ok := splitQualifiedClassName(ref)
		if !ok {
			continue
		}
		written := ref
		if i < len(classInfo.WrittenImplements) {
			written = classInfo.WrittenImplements[i]
		}
		if vm.hiddenInModule(module, name) {
			return vm.runtimeError(instruction, "interface %q is not declared", written)
		}
		if _, isIface := vm.remoteInterface(module, name); isIface {
			continue
		}
		if _, isClass := vm.moduleLoader.ClassValueInModule(module, name); isClass {
			return vm.runtimeError(instruction, "%q is not an interface", written)
		}
	}
	return nil
}

func (vm *VM) checkInterfaceParent(instruction Instruction) error {
	written, err := vm.popVM()
	if err != nil {
		return vm.runtimeError(instruction, "%s", err.Error())
	}
	index, position := instruction.Operands[0], instruction.Operands[1]
	if vm.moduleLoader == nil || index < 0 || int(index) >= len(vm.curMod.Chunk.Interfaces) {
		return nil
	}
	parents := vm.curMod.Chunk.Interfaces[index].Parents
	if position < 0 || int(position) >= len(parents) {
		return nil
	}
	module, name, ok := splitQualifiedClassName(parents[position])
	if !ok {
		return nil
	}
	label, _ := written.ToValue().(runtime.String)
	if vm.hiddenInModule(module, name) {
		return vm.runtimeError(instruction, "parent interface %q is not declared", label.Value)
	}
	if _, isIface := vm.remoteInterface(module, name); isIface {
		return nil
	}
	if _, isClass := vm.moduleLoader.ClassValueInModule(module, name); isClass {
		return vm.runtimeError(instruction, "%q is not an interface", label.Value)
	}
	return nil
}

// hiddenInModule reports a class or interface another module declares without exporting it.
func (vm *VM) hiddenInModule(module, name string) bool {
	if module == vm.moduleName {
		return false
	}
	if _, err := vm.moduleLoader.LoadModule(module, module); err != nil {
		return false
	}
	chunk, ok := vm.moduleLoader.ModuleChunk(module)
	if !ok || chunk == nil {
		return false
	}
	for _, export := range chunk.Exports {
		if strings.EqualFold(export.Name, name) {
			return false
		}
	}
	for _, class := range chunk.Classes {
		if strings.EqualFold(class.Name, name) {
			return true
		}
	}
	for _, iface := range chunk.Interfaces {
		if strings.EqualFold(iface.Name, name) {
			return true
		}
	}
	return false
}

// bareTypeName drops a module qualifier, matching how the evaluator names an interface in diagnostics.
func bareTypeName(qualified string) string {
	return qualified[strings.LastIndexByte(qualified, '.')+1:]
}

type remoteInterfaceDefault struct {
	method string
	owner  string
	def    crossModuleDefault
}

func (vm *VM) remoteInterface(module, name string) (InterfaceInfo, bool) {
	if vm.moduleLoader == nil {
		return InterfaceInfo{}, false
	}
	if _, err := vm.moduleLoader.LoadModule(module, module); err != nil {
		return InterfaceInfo{}, false
	}
	return vm.moduleLoader.LookupModuleInterface(module, name)
}

func (vm *VM) localInterface(name string) (InterfaceInfo, bool) {
	for _, iface := range vm.curMod.Chunk.Interfaces {
		if strings.EqualFold(iface.Name, name) {
			return iface, true
		}
	}
	return InterfaceInfo{}, false
}

func (vm *VM) remoteInterfaceDefaults(module string, iface InterfaceInfo, visiting map[string]bool) []remoteInterfaceDefault {
	owner := module + "." + iface.Name
	if visiting[owner] {
		return nil
	}
	visiting[owner] = true
	defer delete(visiting, owner)
	names := make([]string, 0, len(iface.Defaults))
	for method := range iface.Defaults {
		names = append(names, method)
	}
	sort.Strings(names)
	var out []remoteInterfaceDefault
	for _, method := range names {
		indices := iface.Defaults[method]
		if len(indices) == 0 {
			continue
		}
		def := crossModuleDefault{module: module, index: indices[0]}
		if len(indices) > 1 {
			def.overloads = indices
		}
		out = append(out, remoteInterfaceDefault{method: method, owner: owner, def: def})
	}
	for _, parent := range iface.Parents {
		parentModule, parentName := module, parent
		if m, n, ok := splitQualifiedClassName(parent); ok {
			parentModule, parentName = m, n
		}
		parentInfo, ok := vm.remoteInterface(parentModule, parentName)
		if !ok {
			continue
		}
		for _, inherited := range vm.remoteInterfaceDefaults(parentModule, parentInfo, visiting) {
			if _, redeclared := iface.Defaults[inherited.method]; !redeclared {
				out = append(out, inherited)
			}
		}
	}
	return out
}

// localInterfaceRemoteDefaults collects defaults a same-module interface inherits from other modules; its own are compiled in.
func (vm *VM) localInterfaceRemoteDefaults(iface InterfaceInfo, visiting map[string]bool) []remoteInterfaceDefault {
	if visiting[iface.Name] {
		return nil
	}
	visiting[iface.Name] = true
	var out []remoteInterfaceDefault
	for _, parent := range iface.Parents {
		var inherited []remoteInterfaceDefault
		if module, name, ok := splitQualifiedClassName(parent); ok {
			if info, found := vm.remoteInterface(module, name); found {
				inherited = vm.remoteInterfaceDefaults(module, info, map[string]bool{})
			}
		} else if local, found := vm.localInterface(parent); found {
			inherited = vm.localInterfaceRemoteDefaults(local, visiting)
		}
		for _, candidate := range inherited {
			if _, redeclared := iface.Defaults[candidate.method]; !redeclared {
				out = append(out, candidate)
			}
		}
	}
	return out
}

func (vm *VM) remoteInterfaceExtends(owner, ancestor string, visiting map[string]bool) bool {
	if visiting[owner] {
		return false
	}
	visiting[owner] = true
	module, name, ok := splitQualifiedClassName(owner)
	if !ok {
		return false
	}
	iface, found := vm.remoteInterface(module, name)
	if !found {
		return false
	}
	for _, parent := range iface.Parents {
		parentOwner := module + "." + parent
		if strings.Contains(parent, ".") {
			parentOwner = parent
		}
		if strings.EqualFold(parentOwner, ancestor) || vm.remoteInterfaceExtends(parentOwner, ancestor, visiting) {
			return true
		}
	}
	return false
}

type classAbstractnessKey struct {
	loader ModuleLoader
	class  string
}

type classAbstractness struct {
	reason   string
	abstract bool
}

type settledAbstractMethods interface {
	UnimplementedAbstractMethodsSettled(module, className string) (map[string]string, bool)
}

// Reports (reason, true) when the class is @abstract or carries an
// unoverridden @abstract method, crossing module boundaries; settled is false while that may change.
func (vm *VM) classAbstractnessSettled(classInfo *ClassInfo) (string, bool, bool) {
	meta := vm.chunk.sharedMeta
	key := classAbstractnessKey{loader: vm.moduleLoader, class: classInfo.Name}
	if meta != nil {
		if cached, ok := meta.abstractness.Load(key); ok {
			result := cached.(classAbstractness)
			return result.reason, result.abstract, true
		}
	}
	reason, abstract, settled := vm.computeClassAbstractness(classInfo)
	if settled && meta != nil {
		meta.abstractness.Store(key, classAbstractness{reason: reason, abstract: abstract})
	}
	return reason, abstract, settled
}

// computeClassAbstractness reports settled=false while a cross-module ancestor may still be unloaded.
func (vm *VM) computeClassAbstractness(classInfo *ClassInfo) (string, bool, bool) {
	for _, dec := range classInfo.Decorators {
		if strings.EqualFold(dec.Name, "abstract") {
			return "cannot instantiate abstract class " + classInfo.Name, true, true
		}
	}
	overridden := map[string]bool{}
	abstractDecl := map[string]string{}
	walk := func(ci *ClassInfo) {
		for method := range ci.Methods {
			isAbstract := false
			for _, dec := range ci.MethodDecorators[method] {
				if strings.EqualFold(dec.Name, "abstract") {
					isAbstract = true
					break
				}
			}
			if isAbstract {
				if !overridden[method] {
					if _, seen := abstractDecl[method]; !seen {
						abstractDecl[method] = ci.Name
					}
				}
			} else {
				overridden[method] = true
				delete(abstractDecl, method)
			}
		}
	}
	walk(classInfo)
	for ci := classInfo; ci.ParentIndex >= 0 && int(ci.ParentIndex) < len(vm.curMod.Chunk.Classes); {
		ci = &vm.curMod.Chunk.Classes[ci.ParentIndex]
		walk(ci)
	}
	settled := true
	// Same-chunk walk exhausted: abstract methods may be declared on a
	// cross-module ancestor that this chunk's overrides must satisfy.
	if module, parentClass, boundary := vm.crossModuleBoundary(classInfo); boundary && vm.moduleLoader != nil {
		var inherited map[string]string
		if resolver, ok := vm.moduleLoader.(settledAbstractMethods); ok {
			inherited, settled = resolver.UnimplementedAbstractMethodsSettled(module, parentClass)
		} else {
			inherited, settled = vm.moduleLoader.UnimplementedAbstractMethods(module, parentClass), false
		}
		for method, owner := range inherited {
			if !overridden[method] {
				if _, seen := abstractDecl[method]; !seen {
					abstractDecl[method] = owner
				}
			}
		}
	}
	if len(abstractDecl) == 0 {
		return "", false, settled
	}
	var sample, sampleClass string
	for name, owner := range abstractDecl {
		if sample == "" || name < sample {
			sample = name
			sampleClass = owner
		}
	}
	return "cannot instantiate " + classInfo.Name + ": abstract method " + sampleClass + "." + sample + " is not implemented", true, settled
}

func (vm *VM) lookupDunder(classInfo *ClassInfo, canonical, legacy string) ([]int64, string, bool) {
	if indices, ok := vm.lookupMethod(classInfo, canonical); ok {
		return indices, canonical, true
	}
	if indices, ok := vm.lookupMethod(classInfo, legacy); ok {
		return indices, legacy, true
	}
	return nil, "", false
}

func (vm *VM) lookupStaticDunder(classInfo *ClassInfo, canonical, legacy string) ([]int64, string, bool) {
	if indices, ok := vm.lookupStaticMethod(classInfo, canonical); ok {
		return indices, canonical, true
	}
	if indices, ok := vm.lookupStaticMethod(classInfo, legacy); ok {
		return indices, legacy, true
	}
	return nil, "", false
}

func (vm *VM) lookupStaticValue(classInfo *ClassInfo, name string) (int64, bool) {
	if index, ok := classInfo.StaticValues[name]; ok {
		return index, true
	}
	if classInfo.ParentIndex >= 0 && int(classInfo.ParentIndex) < len(vm.curMod.Chunk.Classes) {
		return vm.lookupStaticValue(&vm.curMod.Chunk.Classes[classInfo.ParentIndex], name)
	}
	return 0, false
}

func (vm *VM) lookupStaticMethod(classInfo *ClassInfo, name string) ([]int64, bool) {
	if indices, ok := classInfo.StaticMethods[strings.ToLower(name)]; ok {
		if merged, ok := vm.inheritedOverloadSet(classInfo, strings.ToLower(name), true); ok {
			return merged, true
		}
		return indices, true
	}
	if classInfo.ParentIndex >= 0 && int(classInfo.ParentIndex) < len(vm.curMod.Chunk.Classes) {
		return vm.lookupStaticMethod(&vm.curMod.Chunk.Classes[classInfo.ParentIndex], name)
	}
	return nil, false
}

func (vm *VM) classMatches(classInfo *ClassInfo, target string) bool {
	target = stripModulePrefix(target)
	if runtime.TypeNamesMatch(classInfo.Name, target) {
		return true
	}
	if classInfo.ParentIndex >= 0 && int(classInfo.ParentIndex) < len(vm.curMod.Chunk.Classes) {
		return vm.classMatches(&vm.curMod.Chunk.Classes[classInfo.ParentIndex], target)
	}
	// Same-chunk walk exhausted: a cross-module ancestor may still match.
	if module, parentClass, ok := vm.crossModuleBoundary(classInfo); ok && vm.moduleLoader != nil {
		return vm.moduleLoader.ModuleClassDescendsFrom(module, parentClass, target)
	}
	return false
}

// runtimeInterfacesForClass builds the runtime.Class.Implements slice
// for cross-chunk instanceof. Each implemented interface is captured by
// name (and a flattened parent chain when reachable in the current
// chunk) so `instance instanceof iface` resolves regardless of which
// module declared the interface.
func (vm *VM) runtimeInterfacesForClass(classInfo *ClassInfo) []*runtime.Interface {
	if len(classInfo.Implements) == 0 {
		return nil
	}
	out := make([]*runtime.Interface, 0, len(classInfo.Implements))
	for _, name := range classInfo.Implements {
		out = append(out, vm.buildRuntimeInterface(name, map[string]bool{}))
	}
	return out
}

func (vm *VM) buildRuntimeInterface(name string, seen map[string]bool) *runtime.Interface {
	if name == "" || seen[strings.ToLower(name)] {
		return nil
	}
	seen[strings.ToLower(name)] = true
	module := vm.moduleName
	bareName := name
	if mod, bare, ok := splitQualifiedClassName(name); ok {
		module = mod
		bareName = bare
	}
	iface := &runtime.Interface{Name: name, Module: module}
	if info, ok := vm.lookupInterfaceInfo(name); ok {
		iface.TypeParameters = info.TypeParameters
		for i, parentName := range info.Parents {
			if p := vm.buildRuntimeInterface(parentName, seen); p != nil {
				iface.Parents = append(iface.Parents, p)
				iface.ParentArguments = append(iface.ParentArguments, interfaceParentArguments(info, i))
			}
		}
		return iface
	}
	// A foreign interface's parent chain lives in its declaring chunk, so resolve it through the loader; bare parents are same-module, qualify them (finding 9.17).
	if module != vm.moduleName && vm.moduleLoader != nil {
		if _, err := vm.moduleLoader.LoadModule(module, module); err == nil {
			if info, ok := vm.moduleLoader.LookupModuleInterface(module, bareName); ok {
				iface.TypeParameters = info.TypeParameters
				for i, parentName := range info.Parents {
					if !strings.Contains(parentName, ".") {
						parentName = module + "." + parentName
					}
					if p := vm.buildRuntimeInterface(parentName, seen); p != nil {
						iface.Parents = append(iface.Parents, p)
						iface.ParentArguments = append(iface.ParentArguments, interfaceParentArguments(info, i))
					}
				}
			}
		}
	}
	return iface
}

func interfaceParentArguments(info InterfaceInfo, i int) []string {
	if i < len(info.ParentArguments) {
		return info.ParentArguments[i]
	}
	return nil
}

// runtimeClassForParent constructs a runtime.Class for the parent of the
// given ClassInfo, walking the ParentIndex chain. Returns nil when the
// class has no parent. The returned value's Parent field is set
// recursively so the full chain is reachable via Go pointers - this
// lets cross-module `instanceof` / `reflect.parent` find ancestors
// without falling back to the chunk-local classIndex.
// RuntimeClassValue builds the runtime.Class for a class at classIndex in the executing chunk, with its full ancestor chain (crossing module boundaries via the loader). The loader calls it to materialise a cross-module parent so instanceof / overload / inherited-dunder lookups can walk the whole hierarchy by pointer.
func (vm *VM) RuntimeClassValue(classIndex int64) *runtime.Class {
	if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return nil
	}
	// Loader-backed VMs share one class value per chunk class (see
	// chunkSharedMeta.classValues); a VM without a loader builds method
	// wrappers that capture itself, so it keeps building its own.
	if meta := vm.chunk.sharedMeta; meta != nil && vm.moduleLoader != nil {
		key := classValueKey{loader: vm.moduleLoader, module: vm.moduleName, index: classIndex}
		if cached, ok := meta.classValues.Load(key); ok {
			return cached.(*runtime.Class)
		}
		built := vm.buildRuntimeClassValue(classIndex)
		actual, _ := meta.classValues.LoadOrStore(key, built)
		return actual.(*runtime.Class)
	}
	return vm.buildRuntimeClassValue(classIndex)
}

func (vm *VM) buildRuntimeClassValue(classIndex int64) *runtime.Class {
	classInfo := &vm.curMod.Chunk.Classes[classIndex]
	var implementsArgs [][]string
	if len(classInfo.ImplementsArguments) > 0 {
		implementsArgs = make([][]string, len(classInfo.ImplementsArguments))
		for i, args := range classInfo.ImplementsArguments {
			implementsArgs[i] = vm.canonicalClauseArguments(args, classInfo.TypeParameters)
		}
	}
	class := &runtime.Class{
		Declared:            true,
		Name:                classInfo.Name,
		Module:              vm.moduleName,
		Immutable:           classInfo.Immutable,
		TypeParameters:      append([]string(nil), classInfo.TypeParameters...),
		Methods:             vm.runtimeMethodWrappers(classIndex),
		MethodMetadata:      vm.classFunctionMetadata(classInfo.Methods, "method", 1),
		StaticMetadata:      vm.classFunctionMetadata(classInfo.StaticMethods, "staticMethod", 0),
		Parent:              vm.runtimeClassForParent(&*classInfo),
		ParentArguments:     vm.canonicalClauseArguments(classInfo.ParentArguments, classInfo.TypeParameters),
		Implements:          vm.runtimeInterfacesForClass(&*classInfo),
		ImplementsArguments: implementsArgs,
		Fields:              vm.runtimeFieldsForClass(&*classInfo),
		ImmutableFields:     classInfo.ImmutableFields,
		TypeNamed:           typeNamer(vm.curMod.Chunk, classIndex),
	}
	class.SettleFields()
	return class
}

func (vm *VM) canonicalClauseArguments(args []string, classParams []string) []string {
	out := make([]string, len(args))
	for i, arg := range args {
		arg = vm.expandTypeAliases(arg)
		if ref, err := parser.ParseTypeRef(arg); err == nil {
			ref = typealias.Expand(ref, func(name string) (string, bool) {
				for _, param := range classParams {
					if strings.EqualFold(param, name) {
						return "", false
					}
				}
				resolved := vm.canonicalNominalName(name)
				return resolved, resolved != name
			})
			arg = ref.String()
		}
		out[i] = arg
	}
	return out
}

func (vm *VM) runtimeClassForParent(classInfo *ClassInfo) *runtime.Class {
	if classInfo.ParentIndex >= 0 && int(classInfo.ParentIndex) < len(vm.curMod.Chunk.Classes) {
		return vm.RuntimeClassValue(classInfo.ParentIndex)
	}
	// Cross-module parent: resolve its runtime.Class through the loader (cached) so the chain crosses the module boundary instead of truncating to nil.
	if classInfo.ParentIndex < 0 && vm.moduleLoader != nil && strings.Contains(classInfo.ParentName, ".") {
		if module, parentClass, ok := splitQualifiedClassName(classInfo.ParentName); ok {
			if rc, found := vm.moduleLoader.RuntimeClassFor(module, parentClass); found {
				return rc
			}
		}
	}
	if class, ok := runtime.BuiltinErrorClass(classInfo.ParentName); ok {
		return class
	}
	return nil
}

// runtimeClassMatches walks an instance's runtime.Class parent chain
// (Go pointer-following) and returns true if any ancestor name (or any
// implemented interface name) matches the target. Used as a fallback
// in instanceof / cast / catch when the instance's class was defined
// in a module other than the active chunk, so vm.classIndex doesn't
// have it.
func runtimeClassMatches(class *runtime.Class, target string) bool {
	for c := class; c != nil; c = c.Parent {
		if runtime.TypeNamesMatch(stripModulePrefix(c.Name), target) {
			return true
		}
		for _, iface := range c.Implements {
			if iface != nil && runtimeInterfaceMatches(iface, target) {
				return true
			}
		}
	}
	return false
}

func runtimeInterfaceMatches(iface *runtime.Interface, target string) bool {
	if iface == nil {
		return false
	}
	if runtime.TypeNamesMatch(stripModulePrefix(iface.Name), target) {
		return true
	}
	for _, parent := range iface.Parents {
		if runtimeInterfaceMatches(parent, target) {
			return true
		}
	}
	return false
}

func (vm *VM) classImplements(classInfo *ClassInfo, target string) bool {
	target = stripModulePrefix(target)
	for _, implemented := range classInfo.Implements {
		if vm.interfaceMatches(implemented, target) {
			return true
		}
	}
	if classInfo.ParentIndex >= 0 && int(classInfo.ParentIndex) < len(vm.curMod.Chunk.Classes) {
		return vm.classImplements(&vm.curMod.Chunk.Classes[classInfo.ParentIndex], target)
	}
	return false
}

func (vm *VM) checkTypeParamConstraints(instruction Instruction, function *FunctionInfo, typeBindings map[string]string) error {
	return vm.checkConstraintExprs(instruction, function.TypeParameters, function.TypeParamConstraintExprs, typeBindings)
}

// checkClassConstraints enforces a generic class's own type-parameter constraints against an instance's bindings.
func (vm *VM) checkClassConstraints(instruction Instruction, classInfo *ClassInfo, typeBindings map[string]string) error {
	return vm.checkConstraintExprs(instruction, classInfo.TypeParameters, classInfo.TypeParamConstraintExprs, typeBindings)
}

func (vm *VM) checkInstanceClassConstraints(instruction Instruction, instance *runtime.Instance) error {
	classInfo, ok := vm.classInfo(instance.Class.Name)
	if !ok {
		return nil
	}
	return vm.checkClassConstraints(instruction, &*classInfo, instance.TypeBindings)
}

type constraintKey struct {
	mod         *ModuleContext
	bound, expr string
}

// rememberMetConstraint keeps only satisfied checks: a rejected type may still be loaded later.
func (vm *VM) rememberMetConstraint(key constraintKey) {
	if vm.metConstraints == nil {
		vm.metConstraints = map[constraintKey]struct{}{}
	}
	vm.metConstraints[key] = struct{}{}
}

func (vm *VM) checkConstraintExprs(instruction Instruction, typeParameters []string, constraintExprs []string, typeBindings map[string]string) error {
	if len(constraintExprs) == 0 {
		return nil
	}
	for i, expr := range constraintExprs {
		if expr == "" || i >= len(typeParameters) {
			continue
		}
		paramName := typeParameters[i]
		boundName, ok := typeBindings[paramName]
		if !ok {
			continue
		}
		key := constraintKey{mod: vm.curMod, bound: boundName, expr: expr}
		if _, met := vm.metConstraints[key]; met {
			continue
		}
		classInfo, found := vm.classInfo(boundName)
		if !found {
			if foreign := vm.foreignBoundClass(boundName); foreign != nil {
				if !vm.foreignConstraintSatisfied(boundName, foreign, expr) {
					return vm.typedFault(instruction, "TypeError", fmt.Sprintf("type %s does not satisfy constraint %s for type parameter %s", runtime.DisplayTypeText(boundName), stripOuterConstraintParens(strings.TrimSpace(expr)), paramName))
				}
				vm.rememberMetConstraint(key)
				continue
			}
		}
		if !vm.constraintExprSatisfied(boundName, classInfo, found, expr) {
			return vm.typedFault(instruction, "TypeError", fmt.Sprintf("type %s does not satisfy constraint %s for type parameter %s", runtime.DisplayTypeText(boundName), stripOuterConstraintParens(strings.TrimSpace(expr)), paramName))
		}
		vm.rememberMetConstraint(key)
	}
	return nil
}

// foreignBoundClass resolves a type argument declared in another module (including the entry script) to its runtime class.
func (vm *VM) foreignBoundClass(name string) *runtime.Class {
	if vm.moduleLoader == nil {
		return nil
	}
	value, ok := vm.moduleLoader.FindClassByName(stripModulePrefix(name))
	if !ok {
		return nil
	}
	class, ok := value.(runtime.BytecodeClass)
	if !ok {
		return nil
	}
	rc, _ := vm.moduleLoader.RuntimeClassFor(class.Module, class.Name)
	return rc
}

func (vm *VM) constraintTarget(name string) string {
	if target, ok := vm.curMod.Chunk.ConstraintAliases[name]; ok {
		return vm.expandTypeAliases(target)
	}
	return vm.expandTypeAliases(name)
}

// nominalConstraintMet decides a constraint leaf by declaring module; known is false when the bound type is not a class or enum this VM can find.
func (vm *VM) nominalConstraintMet(boundName, expr string) (met, known bool) {
	module, name, ok := vm.nominalIdentity(expr)
	if !ok {
		return false, false
	}
	boundName, _, _ = strings.Cut(boundName, "<")
	boundModule, bare := runtime.SplitCanonicalTypeName(boundName)
	if strings.EqualFold(bare, name) && strings.EqualFold(boundModule, module) {
		return true, true
	}
	var bound runtime.Value
	if boundModule != "" || vm.moduleName == "" {
		bound = vm.canonicalNominalValue(boundName)
	} else if vm.moduleLoader != nil {
		if class, ok := vm.moduleLoader.RuntimeClassFor("", bare); ok {
			bound = class
		} else if enum := vm.entryEnum(bare); enum != nil {
			bound = enum
		}
	}
	if !runtime.IsNominal(bound, boundModule, bare) {
		return false, strings.EqualFold(bare, name)
	}
	return runtime.NominalSatisfies(bound, module, name), true
}

func (vm *VM) entryEnum(name string) *runtime.EnumDef {
	chunk, ok := vm.moduleLoader.ModuleChunk("")
	if !ok {
		return nil
	}
	return chunkEnum(chunk, name)
}

func chunkEnum(chunk *Chunk, name string) *runtime.EnumDef {
	for _, value := range chunk.Constants {
		if enum, ok := value.(*runtime.EnumDef); ok && strings.EqualFold(enum.Name, name) {
			return enum
		}
	}
	return nil
}

func (vm *VM) foreignConstraintSatisfied(boundName string, class *runtime.Class, expr string) bool {
	expr = stripOuterConstraintParens(strings.TrimSpace(expr))
	if idx := topLevelConstraintOperator(expr, "|"); idx >= 0 {
		return vm.foreignConstraintSatisfied(boundName, class, expr[:idx]) || vm.foreignConstraintSatisfied(boundName, class, expr[idx+1:])
	}
	if idx := topLevelConstraintOperator(expr, "&"); idx >= 0 {
		return vm.foreignConstraintSatisfied(boundName, class, expr[:idx]) && vm.foreignConstraintSatisfied(boundName, class, expr[idx+1:])
	}
	if target := vm.constraintTarget(expr); target != expr {
		return vm.foreignConstraintSatisfied(boundName, class, target)
	}
	if met, known := vm.nominalConstraintMet(boundName, expr); known {
		return met
	}
	if strings.EqualFold(boundName, expr) {
		return true
	}
	return runtimeClassMatches(class, stripModulePrefix(expr))
}

func (vm *VM) constraintExprSatisfied(boundName string, classInfo *ClassInfo, found bool, expr string) bool {
	expr = stripOuterConstraintParens(strings.TrimSpace(expr))
	if idx := topLevelConstraintOperator(expr, "|"); idx >= 0 {
		return vm.constraintExprSatisfied(boundName, classInfo, found, expr[:idx]) || vm.constraintExprSatisfied(boundName, classInfo, found, expr[idx+1:])
	}
	if idx := topLevelConstraintOperator(expr, "&"); idx >= 0 {
		return vm.constraintExprSatisfied(boundName, classInfo, found, expr[:idx]) && vm.constraintExprSatisfied(boundName, classInfo, found, expr[idx+1:])
	}
	if target := vm.constraintTarget(expr); target != expr {
		return vm.constraintExprSatisfied(boundName, classInfo, found, target)
	}
	if met, known := vm.nominalConstraintMet(boundName, expr); known {
		return met
	}
	// Identity covers primitives and exact class names.
	if strings.EqualFold(boundName, expr) {
		return true
	}
	if !found {
		return false
	}
	return vm.classImplements(classInfo, expr) || vm.classMatches(classInfo, expr)
}

func stripOuterConstraintParens(expr string) string {
	for strings.HasPrefix(expr, "(") && strings.HasSuffix(expr, ")") {
		depth := 0
		wraps := true
		for i, r := range expr {
			switch r {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 && i != len(expr)-1 {
					wraps = false
				}
			}
			if depth < 0 {
				return expr
			}
		}
		if !wraps || depth != 0 {
			return expr
		}
		expr = strings.TrimSpace(expr[1 : len(expr)-1])
	}
	return expr
}

func topLevelConstraintOperator(expr string, op string) int {
	depth := 0
	for i, r := range expr {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		default:
			if depth == 0 && string(r) == op {
				return i
			}
		}
	}
	return -1
}

func (vm *VM) interfaceMatches(name string, target string) bool {
	/* Stored interface names may be module-qualified (e.g.
	 * "repository.Repository") for cross-module `implements` refs;
	 * the caller already strips the prefix from `target`, so match
	 * the stored name's trailing identifier too. */
	if strings.EqualFold(stripModulePrefix(name), target) {
		return true
	}
	for _, iface := range vm.chunk.Interfaces {
		if !strings.EqualFold(iface.Name, name) {
			continue
		}
		for _, parent := range iface.Parents {
			if vm.interfaceMatches(parent, target) {
				return true
			}
		}
	}
	return false
}

func (vm *VM) lookupInterfaceInfo(name string) (InterfaceInfo, bool) {
	for _, iface := range vm.chunk.Interfaces {
		if strings.EqualFold(iface.Name, name) {
			return iface, true
		}
	}
	return InterfaceInfo{}, false
}

// primitiveMethodValue binds a primitive's method to its receiver as a callable value.
func (vm *VM) primitiveMethodValue(receiver runtime.Value, name string) runtime.Function {
	return runtime.Function{
		Name:              receiver.TypeName() + "." + name,
		PrimitiveReceiver: receiver,
		PrimitiveMethod:   name,
		Native: func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			return vm.callDeferredValueMethod(Instruction{}, receiver, name, args)
		},
		Rebinding: &runtime.MethodRebinding{Receiver: receiver, Rebind: func(copy runtime.Value) (runtime.Function, bool) {
			return vm.primitiveMethodValue(copy, name), true
		}},
	}
}

// rebindableMethod lets a deep copy rebind an instance method value to the copied receiver.
func (vm *VM) rebindableMethod(value runtime.Value, instance *runtime.Instance, name string) runtime.Value {
	fn, ok := value.(runtime.Function)
	if !ok || instance == nil {
		return value
	}
	fn.Rebinding = &runtime.MethodRebinding{Receiver: instance, Rebind: func(copy runtime.Value) (runtime.Function, bool) {
		receiver, ok := copy.(*runtime.Instance)
		if !ok {
			return runtime.Function{}, false
		}
		rebound, ok := vm.instanceMethodValue(receiver, name)
		if !ok {
			return runtime.Function{}, false
		}
		fn, ok := rebound.(runtime.Function)
		return fn, ok
	}}
	return fn
}

// nativeClassMethodValue binds a native-module class method to instance.
func nativeClassMethodValue(method runtime.Function, instance *runtime.Instance) runtime.Function {
	bound := method
	bound.Identity = runtime.NewFunctionIdentity()
	bound.Native = func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return method.Native(instance, args)
	}
	if method.NativeFrom != nil {
		bound.NativeFrom = func(caller any, _ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			return method.NativeFrom(caller, instance, args)
		}
	}
	bound.Rebinding = &runtime.MethodRebinding{Receiver: instance, Rebind: func(copy runtime.Value) (runtime.Function, bool) {
		receiver, ok := copy.(*runtime.Instance)
		if !ok {
			return runtime.Function{}, false
		}
		return nativeClassMethodValue(method, receiver), true
	}}
	return bound
}

func (vm *VM) writeField(instance *runtime.Instance, name string, value runtime.Value) {
	locked := vm.lockProgramWrite()
	instance.SetField(name, value)
	runtime.UnlockProgramWrite(locked)
}
