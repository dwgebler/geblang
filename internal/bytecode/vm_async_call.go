package bytecode

import (
	"errors"
	"fmt"
	"slices"

	"geblang/internal/runtime"
)

// asyncCall calls args[0] with the rest and gives its final value, running an async function's body on this goroutine.
func (vm *VM) asyncCall(args []runtime.Value, names []string) (runtime.Value, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("async.call expects a function argument")
	}
	fn, args := args[0], args[1:]
	if len(names) > 0 {
		names = names[1:]
	}
	if instance, ok := fn.(*runtime.Instance); ok {
		if method, found := vm.instanceMethodValue(instance, "__invoke"); found {
			fn = method
		}
	}
	if !vm.isFunctionValue(fn) {
		return nil, fmt.Errorf("async.call expects a function, got %s", fn.TypeName())
	}
	mayStartTask := vm.mayStartTask(fn)
	fn, args, names, err := vm.orderCallableArgs(fn, args, names)
	if err != nil {
		return nil, err
	}
	if mayStartTask {
		defer vm.withdrawBody(vm.expectBody())
	}
	saved := vm.hofCallLine
	vm.hofCallLine = vm.nativeCallLine
	result, err := vm.callOrdered(fn, args, names)
	vm.hofCallLine = saved
	return runtime.SettleCall(result, err)
}

// callWithNames calls fn with named arguments bound against its own signature.
func (vm *VM) callWithNames(fn runtime.Value, args []runtime.Value, names []string) (runtime.Value, error) {
	fn, args, names, err := vm.orderCallableArgs(fn, args, names)
	if err != nil {
		return nil, err
	}
	return vm.callOrdered(fn, args, names)
}

// callOrdered calls what orderCallableArgs returned.
func (vm *VM) callOrdered(fn runtime.Value, args []runtime.Value, names []string) (runtime.Value, error) {
	if len(names) == 0 {
		return vm.callCallable(fn, args)
	}
	if set, ok := fn.(runtime.OverloadedFunction); ok {
		return vm.callOverloadedNamed(set, args, names, nil)
	}
	return fn.(runtime.Function).NativeNamed(vm, args, names)
}

func (vm *VM) isFunctionValue(value runtime.Value) bool {
	switch fn := value.(type) {
	case runtime.BytecodeFunction, runtime.BytecodeClosure, runtime.OverloadedFunction, runtime.Function:
		return true
	case runtime.DecoratorTarget:
		return fn.Callable != nil && vm.isFunctionValue(fn.Callable)
	}
	return false
}

// orderCallableArgs puts named arguments in fn's parameter order; names are left only for a value that takes them itself.
func (vm *VM) orderCallableArgs(fn runtime.Value, args []runtime.Value, names []string) (runtime.Value, []runtime.Value, []string, error) {
	named := false
	for _, name := range names {
		named = named || name != ""
	}
	if !named {
		return fn, args, nil, nil
	}
	switch value := fn.(type) {
	case runtime.DecoratorTarget:
		if inner, ok := value.Callable.(runtime.Function); !ok || inner.NativeNamed != nil || value.Function == nil {
			return vm.orderCallableArgs(value.Callable, args, names)
		}
		params := make([]string, len(value.Function.Parameters))
		for i, param := range value.Function.Parameters {
			params[i] = param.Name
		}
		ordered, err := orderNamedByParamNames(value.Function.Name, args, names, params)
		return fn, ordered, nil, err
	case runtime.Function:
		if value.NativeNamed == nil {
			return nil, nil, nil, errors.New(runtime.NamedArgsUnsupported)
		}
		return fn, args, names, nil
	case runtime.OverloadedFunction:
		if len(value.Callables) > 0 {
			selected, ordered, err := vm.selectBoundNamed(Instruction{}, value, args, names)
			return selected, ordered, nil, callerFault(err)
		}
		return fn, args, names, nil
	}
	ordered, err := vm.reorderCallableNamedArgs(Instruction{}, fn, args, names)
	return fn, ordered, nil, callerFault(err)
}

// mayStartTask reports whether fn could start a task; which one runs is for the call itself to decide.
func (vm *VM) mayStartTask(fn runtime.Value) bool {
	switch value := fn.(type) {
	case runtime.DecoratorTarget:
		return value.Function != nil && value.Function.Async || vm.mayStartTask(value.Callable)
	case runtime.BytecodeFunction:
		return value.Async || vm.asyncIn(value.Module, value.Index)
	case runtime.BytecodeClosure:
		return vm.asyncIn(value.Module, value.FunctionIndex)
	case runtime.OverloadedFunction:
		return anyAsync(value.Overloads)
	case runtime.Function:
		if vm.isPlainMethodValue(value) {
			return false
		}
		return value.Async || value.NativeTyped != nil || value.NativeFrom != nil || value.Metadata != nil && (value.Metadata.Async || anyAsync(value.Metadata.Overloads))
	}
	return false
}

// isPlainMethodValue reports a bound method with one undecorated, ordinary body.
func (vm *VM) isPlainMethodValue(fn runtime.Function) bool {
	if fn.MethodTarget == nil || fn.Async || fn.Metadata == nil || fn.Metadata.Async || len(fn.Metadata.Overloads) > 0 {
		return false
	}
	info, ok := vm.functionInfoIn(fn.MethodTarget.Module, fn.MethodTarget.Index)
	return ok && !info.Async && len(info.Decorators) == 0
}

// runsOwnBody reports whether a call of fn runs bytecode of this VM's own module.
func (vm *VM) runsOwnBody(fn runtime.Value) bool {
	switch value := fn.(type) {
	case runtime.BytecodeFunction:
		return value.Module == vm.moduleName
	case runtime.BytecodeClosure:
		return value.Module == vm.moduleName
	case runtime.OverloadedFunction:
		return value.Module == vm.moduleName
	case runtime.Function:
		return value.BridgeOrigin != nil && vm.runsOwnBody(value.BridgeOrigin)
	}
	return false
}

// isDecorated reports a function value a decorator may have replaced.
func (vm *VM) isDecorated(fn runtime.Value) bool {
	switch value := fn.(type) {
	case runtime.OverloadedFunction:
		return len(value.Signatures) > 0
	case runtime.BytecodeFunction:
		if value.Module == vm.moduleName {
			return vm.decoratedFuncs[value.Index] != nil
		}
		info, ok := vm.functionInfoIn(value.Module, value.Index)
		return ok && len(info.Decorators) > 0
	}
	return false
}

func anyAsync(forms []runtime.Function) bool {
	return slices.ContainsFunc(forms, func(form runtime.Function) bool { return form.Async })
}

func (vm *VM) asyncIn(module string, index int64) bool {
	info, ok := vm.functionInfoIn(module, index)
	return ok && info.Async
}
