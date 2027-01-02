package bytecode

import (
	"strings"
	"sync"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/parser"
	"geblang/internal/runtime"
)

var bindingRefCache sync.Map

func parsedBindingRef(bound string) *ast.TypeRef {
	if cached, ok := bindingRefCache.Load(bound); ok {
		ref, _ := cached.(*ast.TypeRef)
		return ref
	}
	ref, err := parser.ParseTypeRef(bound)
	if err != nil {
		ref = nil
	}
	bindingRefCache.Store(bound, ref)
	return ref
}

// execRare runs an opcode the dispatch loop has no case for and returns where to go on.
//
//go:noinline
func (vm *VM) execRare(instruction *Instruction, ip int) (int, error) {
	if instruction.Op == opStop {
		vm.stopIP = ip
		return 0, errStopped
	}
	if instruction.Op == opCompiled {
		return vm.runCompiled(instruction, ip)
	}
	if instruction.Op != OpCallBody {
		return ip, vm.execRareOp(*instruction)
	}
	vm.callSiteLine = int(instruction.Line)
	next, err := vm.call(*instruction, ip)
	vm.callSiteLine = 0
	return next, err
}

// execRareOp runs opcodes kept out of the dispatch loop so they do not grow its hot path.
func (vm *VM) execRareOp(instruction Instruction) error {
	switch instruction.Op {
	case OpWrapperTail:
		return errWrapperEntry
	case OpDeclareFunction:
		name, err := vm.constantStringAt(instruction, instruction.Operands[1], "function name must be string")
		if err != nil {
			return err
		}
		return vm.defineLocalVM(instruction.Operands[0], runtime.VMValueFromValue(runtime.PendingFunction{Name: name}))
	case OpDeclareInterface:
		if index := instruction.Operands[0]; index >= 0 && int(index) < len(vm.curMod.Chunk.Interfaces) {
			if marker := vm.curMod.Chunk.Interfaces[index].DeclMarker; marker > 0 {
				if err := vm.setGlobal(marker-1, runtime.Bool{Value: true}); err != nil {
					return vm.runtimeError(instruction, "%s", err.Error())
				}
			}
		}
		return nil
	case OpCheckInterfaceDeclared:
		if err := vm.interfaceDeclaredError(instruction.Operands[0]); err != nil {
			return vm.runtimeError(instruction, "%s", err.Error())
		}
		return nil
	case OpCheckAssertBool:
		top, err := vm.peek()
		if err != nil {
			return vm.runtimeError(instruction, "%s", err.Error())
		}
		if _, ok := top.(runtime.Bool); !ok {
			return vm.typedFault(instruction, "TypeError", "assert condition must be bool, got "+top.TypeName())
		}
		return nil
	case OpMatchTypeKind:
		top, err := vm.peek()
		if err != nil {
			return vm.runtimeError(instruction, "%s", err.Error())
		}
		if len(instruction.Operands) > 0 && instruction.Operands[0] == 0 {
			_, isEnum := top.(*runtime.EnumDef)
			vm.push(runtime.Bool{Value: isEnum})
			return nil
		}
		vm.push(runtime.Bool{Value: runtime.CaseNameIsType(top)})
		return nil
	case OpMatchModuleMember:
		canonical, err := vm.constantStringAt(instruction, instruction.Operands[0], "module name must be string")
		if err != nil {
			return err
		}
		name, err := vm.constantStringAt(instruction, instruction.Operands[1], "member name must be string")
		if err != nil {
			return err
		}
		value, ok := vm.caseModuleMember(canonical, name)
		if !ok {
			vm.push(runtime.Null{})
			vm.push(runtime.Bool{Value: true})
			return nil
		}
		vm.push(value)
		vm.push(runtime.Bool{Value: runtime.CaseNameIsType(value)})
		return nil
	case OpDisplayString, OpPrint, OpPrintln:
		return vm.execDisplayOp(instruction)
	case OpLoadInterface:
		return vm.loadInterface(instruction)
	case OpLoadTypeParam:
		return vm.loadTypeParam(instruction)
	case OpLoadErrorClass:
		name, err := vm.constantString(instruction, "error class name must be string")
		if err != nil {
			return err
		}
		class, ok := runtime.BuiltinErrorClass(name)
		if !ok {
			return vm.fatalError(instruction, "unknown built-in error class %s", name)
		}
		vm.push(class)
		return nil
	}
	return vm.fatalError(instruction, "unknown opcode %d", instruction.Op)
}

// OpGetField's optional second operand: the receiver is a built-in type written by name, not a held Type value.
const getFieldTypeNamespace int64 = 1

// OpTypeOf's optional operand for `x.type`, where a field named type comes first; typeOfNamedType when x spells an imported type by name.
const (
	typeOfNamedType int64 = 1
	typeOfMember    int64 = 2
)

// OpLoadTypeParam's optional third operand: the value is constructed, or its .type is taken.
const (
	typeParamLoadConstruct int64 = 1
	typeParamLoadTypeOf    int64 = 2
)

func (vm *VM) loadTypeParam(instruction Instruction) error {
	if len(instruction.Operands) < 2 {
		return vm.fatalError(instruction, "type parameter load has invalid operands")
	}
	name, err := vm.constantStringAt(instruction, instruction.Operands[0], "type parameter name must be string")
	if err != nil {
		return err
	}
	owner, err := vm.constantStringAt(instruction, instruction.Operands[1], "type parameter owner must be string")
	if err != nil {
		return err
	}
	bound := ""
	if n := len(vm.frames); n > 0 {
		bound = vm.frames[n-1].typeBindings[name]
	}
	if bound == "" {
		return vm.callPropagate(instruction, runtime.TypeParamUnboundError(name, owner))
	}
	mode := int64(0)
	if len(instruction.Operands) > 2 {
		mode = instruction.Operands[2]
	}
	if undeclared, ok := vm.undeclaredBindingName(bound); ok {
		return vm.callPropagate(instruction, runtime.TypeNotDeclaredError{Name: undeclared})
	}
	value, err := vm.typeParamBindingValue(name, bound)
	if err != nil && mode == typeParamLoadTypeOf {
		if nominal, ok := runtime.NominalTypeBindingName(parsedBindingRef(bound)); ok {
			value, err = runtime.Type{Name: nominal}, nil
		}
	} else if err != nil && mode != typeParamLoadConstruct {
		if nominal, ok := vm.nominalBindingValue(bound); ok {
			value, err = nominal, nil
		}
	}
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	if _, builtin := value.(runtime.Type); builtin && mode == typeParamLoadConstruct {
		return vm.callPropagate(instruction, runtime.TypeParamNotConstructibleError(name, bound))
	}
	if mode == typeParamLoadTypeOf {
		value = typeNameValueType(value)
	}
	vm.push(value)
	return nil
}

// typeNameValueType is `.type` on a type written by name: that type itself.
func typeNameValueType(value runtime.Value) runtime.Value {
	switch v := value.(type) {
	case runtime.Type:
		return v
	case runtime.BytecodeClass:
		return runtime.Type{Name: v.Name}
	case *runtime.Class:
		return runtime.Type{Name: v.Name}
	case runtime.BoundClass:
		return runtime.Type{Name: runtime.ClassValueName(v.Class)}
	}
	return runtime.Type{Name: value.TypeName()}
}

func (vm *VM) typeParamBindingValue(name, bound string) (runtime.Value, error) {
	kind, className, args := runtime.ClassifyTypeParamBinding(parsedBindingRef(bound))
	switch kind {
	case runtime.TypeParamBindingBuiltin:
		return runtime.Type{Name: className}, nil
	case runtime.TypeParamBindingClass:
		class, ok := vm.classByBoundName(className)
		if !ok {
			return nil, runtime.TypeParamNotClassError(name, bound)
		}
		if len(args) == 0 {
			return class, nil
		}
		return runtime.BoundClass{Class: class, TypeArgs: args}, nil
	}
	return nil, runtime.TypeParamNotClassError(name, bound)
}

// nominalBindingValue is the interface or enum a binding names, the value writing that name gives.
func (vm *VM) nominalBindingValue(bound string) (runtime.Value, bool) {
	kind, name, _ := runtime.ClassifyTypeParamBinding(parsedBindingRef(bound))
	if kind != runtime.TypeParamBindingClass {
		return nil, false
	}
	module, member := vm.moduleName, name
	dot := strings.LastIndexByte(name, '.')
	if dot > 0 {
		module, member = name[:dot], name[dot+1:]
	}
	if enum, ok := vm.enumInModule(module, member); ok {
		return enum, true
	}
	if module == vm.moduleName {
		if info, ok := vm.lookupInterfaceInfo(member); ok && info.Name == member {
			return vm.interfaceValueIn(module, info), true
		}
	} else if info, ok := vm.remoteInterface(module, member); ok && info.Name == member {
		return vm.interfaceValueIn(module, info), true
	}
	if dot > 0 {
		return nil, false
	}
	if finder, ok := vm.moduleLoader.(interfaceFinder); ok {
		if home, info, found := finder.FindInterfaceByName(member); found {
			return vm.interfaceValueIn(home, info), true
		}
	}
	if vm.moduleName != "" {
		if enum, ok := vm.enumInModule("", member); ok {
			return enum, true
		}
	}
	return nil, false
}

// undeclaredBindingName is the member a binding names when it is a type of the running module whose declaration has not run.
func (vm *VM) undeclaredBindingName(bound string) (string, bool) {
	kind, name, _ := runtime.ClassifyTypeParamBinding(parsedBindingRef(bound))
	if kind != runtime.TypeParamBindingClass {
		return "", false
	}
	member := name
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		member = name[dot+1:]
		if name[:dot] != vm.moduleName {
			return member, vm.remoteTypeUndeclared(name[:dot], member)
		}
	}
	if index, ok := vm.classIndex[strings.ToLower(member)]; ok && int(index) < len(vm.chunk.Classes) && vm.chunk.Classes[index].Name == member {
		return member, vm.classDeclaredError(int64(index)) != nil
	}
	if info, ok := vm.lookupInterfaceInfo(member); ok && info.Name == member {
		return member, !vm.interfaceDeclarationRan(member)
	}
	for _, constant := range vm.chunk.Constants {
		if enum, ok := constant.(*runtime.EnumDef); ok && enum.Name == member {
			return member, !enum.InterfacesBound()
		}
	}
	return "", false
}

// remoteTypeUndeclared reports a type of another module whose declaration has not run, such as one still loading.
func (vm *VM) remoteTypeUndeclared(module, member string) bool {
	if vm.moduleLoader == nil {
		return false
	}
	chunk, ok := vm.moduleLoader.ModuleChunk(module)
	if !ok || chunk == nil {
		return false
	}
	marker := int64(0)
	for i := range chunk.Classes {
		if chunk.Classes[i].Name == member {
			marker = chunk.Classes[i].DeclMarker
		}
	}
	for i := range chunk.Interfaces {
		if chunk.Interfaces[i].Name == member {
			marker = chunk.Interfaces[i].DeclMarker
		}
	}
	if marker > 0 {
		reader, ok := vm.moduleLoader.(moduleVariableReader)
		if !ok {
			return false
		}
		_, declared := reader.ModuleVariable(module, marker-1, vm)
		return !declared
	}
	for _, constant := range chunk.Constants {
		if enum, ok := constant.(*runtime.EnumDef); ok && enum.Name == member {
			return !enum.InterfacesBound()
		}
	}
	return false
}

// classByBoundName resolves a binding's class name, which is spelled as at the binding call site and may belong to another module.
func (vm *VM) classByBoundName(name string) (runtime.Value, bool) {
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		prefix, member := name[:dot], name[dot+1:]
		if vm.moduleLoader != nil {
			if class, ok := vm.moduleLoader.ClassValueInModule(prefix, member); ok {
				return class, true
			}
		}
		name = member
	}
	class, ok := vm.resolveDeserializeClass(name)
	if !ok {
		return nil, false
	}
	if bc, isClass := class.(runtime.BytecodeClass); isClass && bc.Name != name {
		return nil, false
	}
	return class, true
}

func classTypeBindings(params []string, typeArgs []string) map[string]string {
	if len(typeArgs) == 0 {
		return nil
	}
	bindings := make(map[string]string, len(typeArgs))
	for i, param := range params {
		if i < len(typeArgs) {
			bindings[param] = typeArgs[i]
		}
	}
	return bindings
}

func (vm *VM) boundFieldTypeInfos(class runtime.BytecodeClass, typeArgs []string) []native.ClassFieldInfo {
	var target runtime.Value = class
	if len(typeArgs) > 0 {
		target = runtime.BoundClass{Class: class, TypeArgs: typeArgs}
	}
	fields, _ := vm.classFieldsForConversion(target)
	return fields
}

// caseModuleMember reads a module member without failing, a source export first as the evaluator does.
func (vm *VM) caseModuleMember(canonical, name string) (runtime.Value, bool) {
	if vm.moduleLoader != nil {
		if module, err := vm.moduleLoader.LoadModule(canonical, ""); err == nil && module != nil {
			if value, ok := vm.moduleExport(module, name); ok {
				return value, true
			}
		}
	}
	return vm.nativeMemberValue(canonical, name)
}
