package bytecode

import "geblang/internal/runtime"

// valueCallSignature resolves a function value to the declaration whose parameters type its int-literal arguments.
func (vm *VM) valueCallSignature(callee runtime.Value) (FunctionInfo, int, map[string]string, bool) {
	switch f := callee.(type) {
	case runtime.BytecodeFunction:
		if f.Raw || f.ParameterOnly {
			return FunctionInfo{}, 0, nil, false
		}
		info, ok := vm.functionInfoIn(f.Module, f.Index)
		return info, 0, f.TypeBindings, ok
	case runtime.BytecodeClosure:
		info, ok := vm.functionInfoIn(f.Module, f.FunctionIndex)
		return info, len(f.Upvalues), f.TypeBindings, ok
	case runtime.Function:
		if f.BridgeOrigin != nil {
			return vm.valueCallSignature(f.BridgeOrigin)
		}
	case runtime.DecoratorTarget:
		if f.Callable != nil {
			return vm.valueCallSignature(f.Callable)
		}
	}
	return FunctionInfo{}, 0, nil, false
}

// typeValueCallLiterals widens a function value call's int-literal arguments in place, as a direct call to the same declaration would.
func (vm *VM) typeValueCallLiterals(callee runtime.Value, args []runtime.Value, names []string, literals []bool) {
	info, offset, bindings, ok := vm.valueCallSignature(callee)
	if !ok {
		return
	}
	if len(names) == 0 {
		vm.typeLiteralArgs(&info, args, offset, literals, bindings)
		return
	}
	// A copy, so that only this path puts the declaration on the heap.
	named := info
	vm.typeNamedLiteralInfos([]*FunctionInfo{&named}, offset, args, names, literals, boundNames(bindings))
}
