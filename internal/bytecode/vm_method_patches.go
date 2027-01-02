package bytecode

import (
	"strings"

	"geblang/internal/runtime"
)

// methodPatchFor returns the test.patch replacement for entering function with receiver.
func (vm *VM) methodPatchFor(function *FunctionInfo, receiver runtime.Value) (runtime.Value, bool) {
	if !runtime.MethodPatchesActive() || function.receiverOffset() == 0 || function.isCompiledConstructor() {
		return nil, false
	}
	instance, ok := receiver.(*runtime.Instance)
	if !ok {
		return nil, false
	}
	class, method, ok := strings.Cut(function.Name, ".")
	if !ok {
		return nil, false
	}
	return runtime.ResolveMethodPatch(instance, vm.moduleName, class, method)
}

// enterMethodPatch runs a replacement in place of a method body and leaves its result where the body's return value would go; no frame is pushed.
func (vm *VM) enterMethodPatch(instruction Instruction, ip int, replacement runtime.Value, args []runtime.Value, returnOverride runtime.Value) (int, error) {
	result, err := vm.callCallable(replacement, args)
	if err != nil {
		return vm.propagateCallbackError(instruction, ip, err)
	}
	if returnOverride != nil {
		result = returnOverride
	}
	vm.push(result)
	vm.methodPatchPushed = true
	return ip, nil
}

// startStackArgs enters function with arguments sliced off the stack top, then clears the vacated slots except one now holding a patched method's result.
func (vm *VM) startStackArgs(instruction Instruction, ip int, function *FunctionInfo, stackArgs []runtime.VMValue) (int, error) {
	return vm.enterStackArgs(instruction, ip, function, stackArgs, false)
}

func (vm *VM) enterStackArgs(instruction Instruction, ip int, function *FunctionInfo, stackArgs []runtime.VMValue, prevalidated bool) (int, error) {
	return vm.enterStackArgsChecked(instruction, ip, function, stackArgs, prevalidated, 0)
}

func (vm *VM) enterStackArgsProven(instruction Instruction, ip int, function *FunctionInfo, stackArgs []runtime.VMValue, proven uint64) (int, error) {
	return vm.enterStackArgsChecked(instruction, ip, function, stackArgs, false, proven)
}

func (vm *VM) enterStackArgsChecked(instruction Instruction, ip int, function *FunctionInfo, stackArgs []runtime.VMValue, prevalidated bool, proven uint64) (int, error) {
	vm.methodPatchPushed = false
	nextIP, err := vm.enterFunctionVMValueProven(instruction, ip, function, stackArgs, nil, prevalidated, proven)
	if vm.methodPatchPushed {
		vm.methodPatchPushed = false
		releaseBoxed(stackArgs[1:])
		return nextIP, err
	}
	releaseBoxed(stackArgs)
	return nextIP, err
}

// callDecoratedMethod runs a decorated method, or its patch in place of the whole decorated method.
func (vm *VM) callDecoratedMethod(functionIndex int64, decorated runtime.Value, args []runtime.Value, instance *runtime.Instance) (runtime.Value, error) {
	if instance != nil && runtime.MethodPatchesActive() {
		if replacement, ok := vm.methodPatchFor(&vm.curMod.Chunk.Functions[functionIndex], instance); ok {
			return vm.callCallable(replacement, append([]runtime.Value{instance}, args...))
		}
	}
	vm.decoratedCall = vm.curMod.Chunk.Functions[functionIndex].Name
	result, err := vm.callCallableWithForwardThis(decorated, args, instance, functionIndex)
	vm.decoratedCall = ""
	if vm.curMod.Chunk.Functions[functionIndex].Async {
		return settleWrapperTask(result, err)
	}
	return result, err
}

// startResolved enters a hook, operator or parent method already resolved to index as a call by name does, through its decorators; slots starts with instance, which is nil for a static one.
func (vm *VM) startResolved(instruction Instruction, ip int, index int64, instance *runtime.Instance, slots []runtime.Value, returnOverride runtime.Value) (int, error) {
	function := &vm.curMod.Chunk.Functions[index]
	if !vm.requiresCallSitePolymorphism {
		return vm.startPrevalidatedFunction(instruction, ip, function, slots, returnOverride)
	}
	if err := vm.ensureCallableDecorators(); err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	args := slots
	if instance != nil {
		args = slots[1:]
	}
	var result runtime.Value
	if decorated, ok := vm.decoratedFunc(index); ok {
		if function.Async && !vm.syncMode {
			result = vm.startDecoratedAsync(decorated, args, instance, index, function.Name)
		} else {
			saved := vm.atImplicitCall(instruction.Line)
			value, err := vm.callDecoratedMethod(index, decorated, args, instance)
			vm.callSiteLine = saved
			if err != nil {
				return vm.propagateDecoratedCallbackError(instruction, ip, err, function.Name)
			}
			result = value
		}
	} else if task, ok := vm.startAsyncMethod(index, slots); ok {
		result = task
	} else if function.IsGenerator && !vm.generatorExecution {
		result = vm.lazyGenerator(index, slots)
	} else {
		return vm.startPrevalidatedFunction(instruction, ip, function, slots, returnOverride)
	}
	if returnOverride != nil {
		result = returnOverride
	}
	vm.push(result)
	return ip, nil
}

// RuntimeClassFor resolves a class value to the runtime class its instances carry.
func (vm *VM) RuntimeClassFor(class runtime.BytecodeClass) (*runtime.Class, bool) {
	if class.Module == vm.moduleName && class.Index >= 0 && int(class.Index) < len(vm.curMod.Chunk.Classes) && vm.curMod.Chunk.Classes[class.Index].Name == class.Name {
		return vm.RuntimeClassValue(class.Index), true
	}
	if vm.moduleLoader == nil {
		return nil, false
	}
	return vm.moduleLoader.RuntimeClassFor(class.Module, class.Name)
}

// CallableArity reports how many arguments a function value accepts; ok is false when it cannot tell.
func (vm *VM) CallableArity(fn runtime.Value) (required, max int, variadic, ok bool) {
	var module string
	var index int64
	switch f := fn.(type) {
	case runtime.BytecodeClosure:
		module, index = f.Module, f.FunctionIndex
	case runtime.BytecodeFunction:
		module, index = f.Module, f.Index
	default:
		return 0, 0, false, false
	}
	var info FunctionInfo
	if vm.ownsModule(module) {
		if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
			return 0, 0, false, false
		}
		info = vm.curMod.Chunk.Functions[index]
	} else {
		if vm.moduleLoader == nil {
			return 0, 0, false, false
		}
		foreign, err := vm.moduleLoader.ModuleFunctionInfo(module, index)
		if err != nil {
			return 0, 0, false, false
		}
		info = foreign
	}
	max = len(info.ParamSlots)
	if info.Variadic && max > 0 {
		max--
		variadic = true
	}
	for i := 0; i < max; i++ {
		if i >= len(info.DefaultConstants) || info.DefaultConstants[i] < 0 {
			required++
		}
	}
	return required, max, variadic, true
}
