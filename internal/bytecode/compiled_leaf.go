package bytecode

import (
	"strconv"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

// The helpers below serve instructions that run no Geblang code; when one reports false it has changed nothing.

// bindsTypes reports whether the frame on top has type parameters, which type names in an instruction may mean.
func (vm *VM) bindsTypes() bool {
	if len(vm.frames) == 0 {
		return false
	}
	frame := &vm.frames[len(vm.frames)-1]
	return frame.typeBindings != nil || frame.meta != nil && len(frame.meta.typeParams) > 0
}

// CompiledInstanceOf runs the type test at ip; target is null when the instruction itself names the type.
func (vm *VM) CompiledInstanceOf(ip int, value, target runtime.VMValue) (runtime.VMValue, bool) {
	if vm.bindsTypes() {
		return value, false
	}
	instruction := vm.curMod.Chunk.at(ip)
	name := ""
	if text, ok := target.Boxed.(runtime.String); ok && instruction.Op != OpInstanceOfLocal {
		name = text.Value
	}
	memo, site, typ := vm.checks(), instanceofCheck.site(ip, 0), containerType(value)
	if known := memo.find(site, typ); known != nil && known.target == name && !vm.canonicalNames {
		return runtime.VMValue{Kind: runtime.VMKindBool, I64: boolBit(known.fits)}, true
	}
	base := len(vm.stack)
	vm.pushVM(value)
	var err error
	if instruction.Op == OpInstanceOfLocal {
		err = vm.instanceOfLocal(instruction)
	} else {
		vm.pushVM(target)
		err = vm.instanceOf(*instruction)
	}
	if err != nil || len(vm.stack) != base+1 {
		vm.truncateStack(base)
		return value, false
	}
	result := vm.CompiledPop()
	if typ != nil && name != "" && !vm.canonicalNames && result.Kind == runtime.VMKindBool && vm.namesOneType(name) {
		memo.keep(site, typ, name, result.I64 != 0)
	}
	return result, true
}

// CompiledTypeOf gives typeof value, or value.type when member.
func CompiledTypeOf(value runtime.VMValue, member bool) (runtime.VMValue, bool) {
	name := ""
	switch value.Kind {
	case runtime.VMKindSmallInt:
		name = "int"
	case runtime.VMKindBool:
		name = "bool"
	case runtime.VMKindFloat:
		name = "float"
	case runtime.VMKindNull:
		name = "null"
	default:
		if member {
			if field, ok := runtime.TypeField(value.Boxed); ok {
				return runtime.VMValueOfResult(field), true
			}
		}
		switch v := value.Boxed.(type) {
		case runtime.String, *runtime.Instance, *runtime.List, runtime.Dict, runtime.Set, runtime.Int, runtime.Decimal, runtime.Bytes:
			name = v.TypeName()
		default:
			return value, false
		}
	}
	return runtime.VMValueOfResult(runtime.Type{Name: name}), true
}

// CompiledEntries makes a dict of keys and values in turn.
func CompiledEntries(values []runtime.VMValue) (runtime.VMValue, bool) {
	d := runtime.NewDictHint(len(values) / 2)
	for i := 0; i < len(values); i += 2 {
		key := values[i].ToValue()
		k, err := native.DictKeyChecked(key)
		if err != nil {
			return runtime.VMValueNull, false
		}
		d.PutEntry(k, runtime.DictEntry{Key: key, Value: values[i+1].ToValue()})
	}
	return runtime.VMValueOfResult(d), true
}

func (vm *VM) CompiledInvokable(value runtime.VMValue) bool { return !vm.notInvokable(value.ToValue()) }

// CompiledStatic reads the static member of class that the pool declares at index.
func (vm *VM) CompiledStatic(class, index int64) (runtime.VMValue, bool) {
	if vm.classDeclaredError(class) != nil {
		return runtime.VMValueNull, false
	}
	return runtime.VMValueOfResult(vm.staticValueAt(index)), true
}

// CompiledSetStatic stores a static member; declared is its type, or "" when value is known to fit.
func (vm *VM) CompiledSetStatic(class, index int64, declared string, value runtime.VMValue) bool {
	if vm.classDeclaredError(class) != nil {
		return false
	}
	stored := value.ToValue()
	if declared != "" {
		if _, widens := vm.widenIntTo(stored, declared); widens {
			return false
		}
		spec := vm.typeSpec(declared)
		if !vm.matchValueToTypeSpec(nil, stored, spec) || !vm.bindCollection(stored, spec, nil, nil) {
			return false
		}
	}
	vm.writeStaticValue(index, stored)
	return true
}

// StaticMember returns where the pool declares a static member that no other module, decorator or hook takes part in.
func (c *Chunk) StaticMember(class int64, name string) (index int64, declared string, ok bool) {
	for class >= 0 && int(class) < len(c.Classes) {
		info := &c.Classes[class]
		if index, found := info.StaticValues[name]; found {
			return index, info.StaticTypes[name], index >= 0 && int(index) < len(c.Constants) && len(info.StaticFieldDecorators[name]) == 0
		}
		class = info.ParentIndex
	}
	return 0, "", false
}

// CompiledCell returns the cell that a closure shares a variable through, for the variable's slot to hold.
func CompiledCell(slot runtime.VMValue) runtime.VMValue {
	if slot.Kind == runtime.VMKindBoxed {
		if _, ok := slot.Boxed.(*runtime.BytecodeCell); ok {
			return slot
		}
	}
	captured := slot.ToValue()
	if accumulator, ok := captured.(*runtime.StringAccumulator); ok {
		captured = accumulator.Materialize()
	}
	return runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: &runtime.BytecodeCell{Value: captured}}
}

// CompiledClosure makes a function value over cells; framed tells that the VM's top frame is the one that makes it.
func (vm *VM) CompiledClosure(fn int64, framed bool, cells ...runtime.VMValue) (runtime.VMValue, bool) {
	if framed && vm.bindsTypes() {
		return runtime.VMValueNull, false
	}
	function := &vm.curMod.Chunk.Functions[fn]
	closure := runtime.BytecodeClosure{FunctionIndex: fn, Name: function.Name, Module: vm.moduleName, Upvalues: make([]runtime.Value, len(cells))}
	for i, cell := range cells {
		closure.Upvalues[i] = cell.Boxed
	}
	if len(cells) == 0 && function.Name == "<closure>" {
		closure.Identity = runtime.NewFunctionIdentity()
	}
	return runtime.VMValueOfResult(closure), true
}

// CompiledPrimitive calls a method of a built-in value that takes no callback; grows tells that it changes its receiver.
func (vm *VM) CompiledPrimitive(ip int, name string, grows bool, values []runtime.VMValue) (runtime.VMValue, bool) {
	receiver := values[0]
	if receiver.Kind != runtime.VMKindBoxed || vm.pendingCallTypeArgs != nil {
		return runtime.VMValueNull, false
	}
	switch receiver.Boxed.(type) {
	case *runtime.List:
		// Comparing elements may run __eq.
		if name == "contains" || name == "indexOf" || name == "remove" {
			return runtime.VMValueNull, false
		}
	case runtime.String, runtime.Dict, runtime.Set, runtime.Bytes:
	default:
		return runtime.VMValueNull, false
	}
	var args []runtime.Value
	if len(values) > 1 {
		args = make([]runtime.Value, len(values)-1)
		for i, value := range values[1:] {
			args[i] = value.ToValue()
		}
	}
	locked := grows && vm.lockProgramWrite()
	result, err := vm.primitiveMethodAt(ip, receiver.Boxed, name, args)
	runtime.UnlockProgramWrite(locked)
	if err != nil {
		return runtime.VMValueNull, false
	}
	vm.dropLiteralMarks()
	return runtime.VMValueOfResult(result), true
}

// CompiledClass loads the class value that the pool holds at index.
func (vm *VM) CompiledClass(index int64) runtime.VMValue {
	class := vm.constantValue(index).(runtime.BytecodeClass)
	if decorated, exists := vm.decoratedClass(class.Index); exists {
		return runtime.VMValueOfResult(decorated)
	}
	if class.Module == "" && vm.moduleName != "" && !vm.isWrapperArgConstant(index) {
		class.Module = vm.moduleName
	}
	return runtime.VMValueOfResult(class)
}

// CompiledAssert gives value the type that the instruction at ip declares, outside any generic function.
func (vm *VM) CompiledAssert(ip int, value runtime.VMValue) (runtime.VMValue, bool) {
	constant := vm.curMod.Chunk.at(ip).Operands[0]
	prepared := vm.typeAssertSpecs.at(constant)
	if prepared != nil && (scalarSpecMatchesVMValue(*prepared, value) || bareCollectionMatches(prepared, value)) {
		return value, true
	}
	name := vm.constantValue(constant).(runtime.String).Value
	plain := value.ToValue()
	if widened, ok := vm.widenIntTo(plain, name); ok {
		return runtime.VMValueOfResult(widened), true
	}
	var spec vmTypeSpec
	if prepared != nil {
		spec = *prepared
	} else {
		spec = vm.typeSpec(name)
	}
	if len(spec.args) > 0 && (spec.kind == vmTypeList || spec.kind == vmTypeDict || spec.kind == vmTypeSet) && vm.bindCollection(plain, spec, nil, nil) {
		return value, true
	}
	if !vm.matchValueToTypeSpec(nil, plain, spec) {
		return value, false
	}
	if tagged, ok := vm.tagCollectionWithSpec(plain, spec); ok {
		return runtime.VMValueOfResult(tagged), true
	}
	return value, true
}

// CompiledCast converts between built-in values, or checks that an object has the class it is cast to.
func (vm *VM) CompiledCast(ip int, value runtime.VMValue) (runtime.VMValue, bool) {
	instruction := vm.curMod.Chunk.at(ip)
	if vm.bindsTypes() {
		return value, false
	}
	if instruction.Operands[1] == castCodeString && value.Kind == runtime.VMKindSmallInt {
		return runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: runtime.String{Value: strconv.FormatInt(value.I64, 10)}}, true
	}
	memo, site, typ := vm.checks(), castCheck.site(ip, 0), exactType(value)
	if memo.find(site, typ) != nil && !vm.canonicalNames {
		return value, true
	}
	target := vm.constantValue(instruction.Operands[0]).(runtime.String).Value
	if instruction.Operands[1] != 0 && vmValueHasPrimitiveType(value, target) {
		return value, true
	}
	var local castTarget
	resolved := vm.resolveCastTarget(*instruction, ip, target, &local)
	if resolved.primitive && !castMayDispatch(value) {
		converted, err := castValue(value.ToValue(), resolved.expanded)
		return runtime.VMValueOfResult(converted), err == nil
	}
	if resolved.bindFirst && vm.castCollectionBound(value.ToValue(), resolved) {
		if isCollection(value) && !vm.canonicalNames {
			if typ == nil {
				typ = exactType(value)
			}
			if fitsByType(value, &resolved.spec) {
				memo.keep(site, typ, "", true)
			}
		}
		return value, true
	}
	if value.IsNull() && resolved.spec.nullable && !resolved.canonical {
		return runtime.VMValueNull, true
	}
	if spec := resolved.spec; value.Kind == runtime.VMKindBoxed && !resolved.canonical && spec.ref != nil {
		if declared := runtime.CollectionDeclaredType(value.Boxed); declared != nil && runtime.CollectionTypeAccepts(declared, spec.ref) {
			return value, true
		}
	}
	if value.Kind == runtime.VMKindBoxed && !resolved.canonical && len(resolved.spec.args) == 0 && vmCallableTypeName(resolved.stripped) && vm.isCallableValue(value.Boxed) {
		return value, true
	}
	instance, ok := value.Boxed.(*runtime.Instance)
	if !ok || value.Kind != runtime.VMKindBoxed || resolved.canonical || len(resolved.spec.args) > 0 || instance.HasTypeBindings() || !runtimeClassMatches(instance.Class, resolved.stripped) {
		return value, false
	}
	if !vm.matchValueToTypeSpec(nil, instance, vm.typeRefSpec(resolved.castRef)) {
		return value, false
	}
	memo.keep(site, typ, "", true)
	return value, true
}
