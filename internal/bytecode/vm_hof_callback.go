package bytecode

import (
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// hofCallback calls one callable per element of a collection method, resolving it once and reusing its argument buffer.
type hofCallback struct {
	fn       runtime.Value
	function *FunctionInfo
	index    int64
	prefix   []runtime.VMValue
	label    string
	bridged  bool
	buf      []runtime.VMValue
}

// prepareHofCallback resolves fn for direct inline entry; anything else keeps the generic callable path.
func (vm *VM) prepareHofCallback(fn runtime.Value) *hofCallback {
	cb := &hofCallback{fn: fn}
	if !vm.inDispatchLoop || vm.requiresCallSitePolymorphism || len(vm.pendingTypeBindings) > 0 {
		return cb
	}
	functions := vm.curMod.Chunk.Functions
	inRange := func(index int64) bool { return index >= 0 && int(index) < len(functions) }
	switch f := fn.(type) {
	case runtime.BytecodeFunction:
		if f.Module != vm.moduleName || f.Raw || f.ParameterOnly || len(f.TypeBindings) > 0 || !inRange(f.Index) {
			return cb
		}
		cb.index = f.Index
	case runtime.BytecodeClosure:
		if f.Module != vm.moduleName || f.TypeBindings != nil || !inRange(f.FunctionIndex) || int(functions[f.FunctionIndex].UpvalueCount) != len(f.Upvalues) {
			return cb
		}
		cb.index = f.FunctionIndex
		for _, upvalue := range f.Upvalues {
			cb.prefix = append(cb.prefix, runtime.VMValueFromValue(upvalue))
		}
		if functions[f.FunctionIndex].Name == "<closure>" && f.Name != "<closure>" {
			cb.label = f.Name
		}
	case runtime.Function:
		target := f.MethodTarget
		if target == nil || f.NativeKey != "" || f.PrimitiveMethod != "" || (f.BridgeInvoke != nil && (f.BridgeOrigin != nil || vm.activeReentryHost() != nil)) {
			return cb
		}
		if target.Module != vm.moduleName || target.Instance == nil || len(target.Instance.TypeBindings) > 0 || !inRange(target.Index) {
			return cb
		}
		if !vm.decoratorsApplied || vm.applyingDecorators || (vm.moduleLoader != nil && !vm.reentryActive && vm.reentryHost != nil) {
			return cb
		}
		method := &functions[target.Index]
		if len(method.ParamNames) == 0 || method.ParamNames[0] != "this" || method.isCompiledConstructor() {
			return cb
		}
		cb.index = target.Index
		cb.prefix = []runtime.VMValue{runtime.VMValueFromValue(target.Instance)}
		cb.bridged = vm.moduleLoader != nil
	default:
		return cb
	}
	function := &functions[cb.index]
	if function.Async || function.IsGenerator || function.Variadic || function.SharesParentFrame || function.DefaultOwner != "" || len(function.TypeParameters) > 0 {
		return cb
	}
	if _, decorated := vm.decoratedFuncs[cb.index]; decorated {
		return cb
	}
	cb.function = function
	return cb
}

func (cb *hofCallback) direct(argc int) bool {
	return cb.function != nil && len(cb.prefix)+argc == len(cb.function.ParamSlots) && !runtime.MethodPatchesActive()
}

func (cb *hofCallback) call1(vm *VM, a runtime.Value) (runtime.Value, error) {
	if !cb.direct(1) {
		return vm.callCallable(cb.fn, []runtime.Value{a})
	}
	cb.buf = append(append(cb.buf[:0], cb.prefix...), runtime.VMValueFromValue(a))
	return cb.run(vm)
}

func (cb *hofCallback) call2(vm *VM, a, b runtime.Value) (runtime.Value, error) {
	if !cb.direct(2) {
		return vm.callCallable(cb.fn, []runtime.Value{a, b})
	}
	cb.buf = append(append(cb.buf[:0], cb.prefix...), runtime.VMValueFromValue(a), runtime.VMValueFromValue(b))
	return cb.run(vm)
}

// call takes a slice for callers that already build one.
func (cb *hofCallback) call(vm *VM, args []runtime.Value) (runtime.Value, error) {
	if !cb.direct(len(args)) {
		return vm.callCallable(cb.fn, args)
	}
	cb.buf = append(cb.buf[:0], cb.prefix...)
	for _, a := range args {
		cb.buf = append(cb.buf, runtime.VMValueFromValue(a))
	}
	return cb.run(vm)
}

func (cb *hofCallback) run(vm *VM) (runtime.Value, error) {
	result, err := vm.runInline(cb.function, cb.buf, cb.label)
	if err == nil && cb.bridged {
		result = vm.OwnBridgedValue(result)
	}
	return result, err
}

// extendedCallback prepares on first use; native extended methods only call back their first argument.
func (vm *VM) extendedCallback() native.CallFunc {
	var cb *hofCallback
	return func(fn runtime.Value, args []runtime.Value) (runtime.Value, error) {
		if cb == nil {
			cb = vm.prepareHofCallback(fn)
		}
		return cb.call(vm, args)
	}
}
