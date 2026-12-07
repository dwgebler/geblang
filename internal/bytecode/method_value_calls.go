package bytecode

import "geblang/internal/runtime"

// callMethodValueInPlace runs a same-module bound method value on vm where the loader would either reuse vm or seed a fresh worker from vm's globals; handled is false otherwise.
func (vm *VM) callMethodValueInPlace(module string, index int64, receiverClass string, instance *runtime.Instance, args []runtime.Value, names []string) (runtime.Value, error, bool) {
	if vm == nil || vm.moduleName != module || !vm.decoratorsApplied || vm.applyingDecorators || (!vm.reentryActive && vm.reentryHost != nil) {
		return nil, nil, false
	}
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
		return nil, nil, false
	}
	if fn := &vm.curMod.Chunk.Functions[index]; fn.Async || fn.IsGenerator {
		return nil, nil, false
	}
	if _, decorated := vm.decoratedFuncs[index]; decorated {
		return nil, nil, false
	}
	// A root VM stands in for the worker the loader would borrow, so nested re-entry finds it.
	root := !vm.reentryActive
	vm.reentryActive = true
	vm.reentryDepth++
	vm.AdoptLiteralArgs(vm)
	restore := vm.LabelFunction(index, receiverClass)
	vm.inPlaceEntry = true
	result, err := vm.CallBoundMethodValue(instance, index, args, names, vm.CallTypeArguments())
	vm.inPlaceEntry = false
	restore()
	vm.reentryDepth--
	if root {
		vm.reentryActive = false
	}
	return vm.OwnBridgedValue(result), err, true
}
