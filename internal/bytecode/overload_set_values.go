package bytecode

import (
	"fmt"

	"geblang/internal/runtime"
)

// overloadSetMethodValue makes the value of an overloaded instance method select its overload per call, as a direct call does.
func (vm *VM) overloadSetMethodValue(bound runtime.Value, instance *runtime.Instance, name string) runtime.Value {
	fn, ok := bound.(runtime.Function)
	if !ok || instance == nil || instance.Class == nil || vm.memberOverloadCount(instance.Class.Module, instance.Class.Name, name, false) <= 1 {
		return bound
	}
	loader := vm.moduleLoader
	module, className := instance.Class.Module, instance.Class.Name
	call := func(caller *VM, args []runtime.Value, names []string) (runtime.Value, error) {
		if loader == nil {
			if caller == nil {
				caller = vm
			}
			if len(names) > 0 {
				return caller.CallMethodFastNamed(instance, name, args, names)
			}
			return caller.CallMethod(instance, name, args)
		}
		if len(names) > 0 {
			return loader.CallModuleMethodNamed(module, className, name, instance, args, names, caller)
		}
		return loader.CallModuleMethod(module, className, name, instance, args, caller)
	}
	fn.Name, fn.OverloadOwner = name, instance
	return withOverloadSetDispatch(fn, loader != nil, call, func(caller *VM, args []runtime.Value, names, types []string) (runtime.Value, error) {
		return caller.CallMethodTyped(instance, name, args, names, types)
	})
}

// overloadSetStaticValue is overloadSetMethodValue for a static method of a class declared in this chunk.
func (vm *VM) overloadSetStaticValue(value runtime.Value, classIndex int64, name string) runtime.Value {
	if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
		return value
	}
	classInfo := &vm.curMod.Chunk.Classes[classIndex]
	if vm.memberOverloadCount(vm.moduleName, classInfo.Name, name, true) <= 1 {
		return value
	}
	fn := runtime.Function{Name: name}
	switch v := value.(type) {
	case runtime.Function:
		fn = v
	case runtime.BytecodeClosure:
		fn.Name = name
		if info, ok := vm.functionInfoIn(v.Module, v.FunctionIndex); ok {
			metadata := bytecodeFunctionMetadata(bytecodeFunctionFromInfo(info, v.FunctionIndex, v.Module, false))
			metadata.Target = "method"
			metadata.DefLine, metadata.DefColumn = 0, 0
			fn.Metadata = metadata
		}
	default:
		return value
	}
	metadata := runtime.FunctionMetadata{Name: name, Target: "method"}
	if fn.Metadata != nil {
		metadata = *fn.Metadata
	}
	metadata.Overloads = vm.methodOverloadForms(vm.moduleName, classInfo.Name, name, true)
	fn.Metadata = &metadata
	// Keyed by the overload set, not the receiver, so an inherited set is the parent's value, as on the evaluator.
	if indices, ok := vm.lookupStaticMethod(classInfo, name); ok {
		fn.Identity = runtime.StableFunctionIdentity(fmt.Sprintf("static-overloads:%s:%v", vm.moduleName, indices))
	} else if fn.Identity == nil {
		fn.Identity = runtime.StableFunctionIdentity("static-overloads:" + vm.moduleName + "." + classInfo.Name + "." + name)
	}
	fn.DefinitionLine, fn.DefinitionColumn = 0, 0
	loader := vm.moduleLoader
	class := runtime.BytecodeClass{Module: vm.moduleName, Name: classInfo.Name, Index: classIndex}
	call := func(caller *VM, args []runtime.Value, names []string) (runtime.Value, error) {
		if loader == nil {
			if caller == nil {
				caller = vm
			}
			if len(names) > 0 {
				return caller.CallStaticMethodNamed(classIndex, name, args, names)
			}
			return caller.CallStaticMethod(classIndex, name, args)
		}
		if len(names) > 0 {
			return loader.CallModuleStaticMethodNamed(class, name, args, names, caller)
		}
		return loader.CallModuleStaticMethod(class, name, args, caller)
	}
	fn.OverloadOwner = class
	return withOverloadSetDispatch(fn, loader != nil, call, func(caller *VM, args []runtime.Value, names, types []string) (runtime.Value, error) {
		return caller.CallStaticMethodTyped(classIndex, name, args, names, types)
	})
}

func withOverloadSetDispatch(fn runtime.Function, bridged bool, call func(*VM, []runtime.Value, []string) (runtime.Value, error), typed func(*VM, []runtime.Value, []string, []string) (runtime.Value, error)) runtime.Function {
	fn.MethodTarget, fn.Rebinding, fn.NativeFrom = nil, nil, nil
	fn.Native = func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		return call(nil, args, nil)
	}
	fn.NativeNamed = func(caller any, args []runtime.Value, names []string) (runtime.Value, error) {
		invoker, _ := caller.(*VM)
		return call(invoker, args, names)
	}
	fn.NativeTyped = func(host any, args []runtime.Value, names []string, types []string) (runtime.Value, error) {
		caller := host.(*VM)
		if !bridged && len(types) > 0 {
			return typed(caller, args, names, types)
		}
		previous := caller.typeArgHandoff
		caller.typeArgHandoff = types
		defer func() { caller.typeArgHandoff = previous }()
		return call(caller, args, names)
	}
	fn.BridgeInvoke = nil
	if bridged {
		fn.BridgeInvoke = func(host any, args []runtime.Value) (runtime.Value, error) {
			return call(host.(*VM), args, nil)
		}
	}
	return fn
}
