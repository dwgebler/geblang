package bytecode

import (
	"fmt"
	"strings"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

// enumMethod is an enum method resolved to its home chunk; label names the enum when the body is an interface default from another module.
type enumMethod struct {
	module  string
	indices []int64
	label   string
}

// resolveEnumMethod finds an enum's own method, or the interface default it inherits from another module.
func (vm *VM) resolveEnumMethod(enum *runtime.EnumDef, lower string) (enumMethod, bool) {
	if indices := enum.MethodIndices[lower]; len(indices) > 0 {
		return enumMethod{module: enum.Module, indices: indices}, true
	}
	if fn, ok := vm.enumInterfaceDefault(enum, lower); ok {
		return enumMethod{module: fn.Module, indices: []int64{fn.Index}, label: enum.Name}, true
	}
	return enumMethod{}, false
}

// enumInterfaceDefault finds the default an enum inherits from an interface declared in another module.
func (vm *VM) enumInterfaceDefault(enum *runtime.EnumDef, lower string) (runtime.BytecodeFunction, bool) {
	for _, chosen := range vm.enumRemoteDefaults(enum) {
		if chosen.method == lower {
			return runtime.BytecodeFunction{Module: chosen.def.module, Index: chosen.def.index, ReceiverClass: enum.Name}, true
		}
	}
	return runtime.BytecodeFunction{}, false
}

// enumRemoteDefaults is the winning cross-module default per method an enum adopts and does not declare, in first-seen order.
func (vm *VM) enumRemoteDefaults(enum *runtime.EnumDef) []remoteInterfaceDefault {
	if vm.moduleLoader == nil {
		return nil
	}
	var order []string
	chosen := map[string]remoteInterfaceDefault{}
	for _, ref := range enum.Implements {
		var candidates []remoteInterfaceDefault
		if module, name, ok := splitQualifiedClassName(ref); ok {
			if info, found := vm.remoteInterface(module, name); found {
				candidates = vm.remoteInterfaceDefaults(module, info, map[string]bool{})
			}
		} else if enum.Module == vm.moduleName {
			if local, found := vm.localInterface(ref); found {
				candidates = vm.localInterfaceRemoteDefaults(local, map[string]bool{})
			}
		} else if info, found := vm.remoteInterface(enum.Module, ref); found {
			candidates = vm.remoteInterfaceDefaults(enum.Module, info, map[string]bool{})
		}
		for _, candidate := range candidates {
			if len(enum.MethodIndices[candidate.method]) > 0 {
				continue
			}
			previous, seen := chosen[candidate.method]
			if !seen {
				order = append(order, candidate.method)
				chosen[candidate.method] = candidate
			} else if previous.def != candidate.def && vm.remoteInterfaceExtends(candidate.owner, previous.owner, map[string]bool{}) {
				chosen[candidate.method] = candidate
			}
		}
	}
	out := make([]remoteInterfaceDefault, 0, len(order))
	for _, method := range order {
		out = append(out, chosen[method])
	}
	return out
}

// callDecoratedEnumMethod runs a home-chunk enum method's decorator wrapper with variant as the forwarded receiver; handled is false when the method is undecorated.
func (vm *VM) callDecoratedEnumMethod(index int64, variant runtime.EnumVariant, args []runtime.Value) (result runtime.Value, handled bool, err error) {
	if err := vm.ensureCallableDecorators(); err != nil {
		return nil, true, err
	}
	decorated, ok := vm.decoratedFuncs[index]
	if !ok {
		return nil, false, nil
	}
	async := vm.curMod.Chunk.Functions[index].Async
	if async && !vm.syncMode {
		return vm.startAsyncTask(decorated, args, variant, vm.ownerOf(index), true, vm.curMod.Chunk.Functions[index].Name), true, nil
	}
	result, err = vm.callCallableWithForwardReceiver(decorated, args, variant, index)
	if async {
		result, err = settleWrapperTask(result, err)
	}
	return result, true, err
}

// enumMethodCallReceiver reports the variant leading the arguments of a direct call to a decorated enum method's index.
func (vm *VM) enumMethodCallReceiver(index int64, args []runtime.Value) (runtime.EnumVariant, bool) {
	if len(args) == 0 || !vm.methodReceiverFuncs[index] {
		return runtime.EnumVariant{}, false
	}
	variant, ok := args[0].(runtime.EnumVariant)
	return variant, ok
}

// callEnumMethod calls a resolved enum method on variant, binding named arguments against its declared parameters.
func (vm *VM) callEnumMethod(variant runtime.EnumVariant, method enumMethod, name string, args []runtime.Value, names []string, caller *VM) (runtime.Value, error) {
	if method.module == vm.moduleName && (vm.moduleLoader == nil || len(method.indices) > 1) {
		index, ordered, err := vm.selectEnumOverload(name, method.indices, args, names)
		if err != nil {
			return nil, err
		}
		if result, handled, err := vm.callDecoratedEnumMethod(index, variant, ordered); handled {
			return result, err
		}
		callArgs := append([]runtime.Value{variant}, ordered...)
		if task, ok := vm.startAsyncMethod(index, callArgs); ok {
			return task, nil
		}
		return vm.CallFunctionRaw(index, callArgs)
	}
	if vm.moduleLoader == nil {
		return nil, fmt.Errorf("bytecode module loader is not configured")
	}
	fn := runtime.BytecodeFunction{Module: method.module, Index: method.indices[0], ReceiverClass: method.label}
	ordered := args
	if hasNamedArgument(names) {
		var err error
		ordered, err = vm.moduleLoader.OrderModuleFunctionNamedArgs(fn.Module, fn.Index, 1, args, names, caller)
		if err != nil {
			return nil, err
		}
	}
	callArgs := append([]runtime.Value{variant}, ordered...)
	if info, err := vm.moduleLoader.ModuleFunctionInfo(fn.Module, fn.Index); err == nil && info.Async && !vm.syncMode {
		fn.Async = true
		return vm.startAsyncCallable(fn, callArgs), nil
	}
	return vm.moduleLoader.CallModuleFunction(fn, callArgs, caller)
}

func (vm *VM) selectEnumOverload(name string, indices []int64, args []runtime.Value, names []string) (int64, []runtime.Value, error) {
	if hasNamedArgument(names) {
		return vm.selectRuntimeNamedFunction(Instruction{}, plainOverload(name), indices, args, names, 1)
	}
	index, err := vm.selectRuntimeFunction(Instruction{}, plainOverload(name), indices, args, 1)
	return index, args, err
}

func hasNamedArgument(names []string) bool {
	for _, name := range names {
		if name != "" {
			return true
		}
	}
	return false
}

// enumMethodValue binds a resolved enum method to variant as a callable value.
func (vm *VM) enumMethodValue(variant runtime.EnumVariant, method enumMethod, name string) runtime.Value {
	vm.noteEscape()
	return runtime.Function{
		Identity: runtime.NewFunctionIdentity(),
		Name:     name,
		Metadata: vm.enumMethodMetadata(method, name),
		Native: func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			return vm.callEnumMethod(variant, method, name, args, nil, nil)
		},
		NativeNamed: func(_ *runtime.Instance, args []runtime.Value, names []string) (runtime.Value, error) {
			return vm.callEnumMethod(variant, method, name, args, names, nil)
		},
		BridgeInvoke: func(host any, args []runtime.Value) (runtime.Value, error) {
			caller, _ := host.(*VM)
			return vm.callEnumMethod(variant, method, name, args, nil, caller)
		},
	}
}

func (vm *VM) enumMethodMetadata(method enumMethod, name string) *runtime.FunctionMetadata {
	info, ok := vm.functionInfoIn(method.module, method.indices[0])
	if !ok {
		return nil
	}
	metadata := bytecodeFunctionMetadata(bytecodeFunctionFromInfo(info, method.indices[0], method.module, false))
	metadata.Name = name
	metadata.Target = "method"
	metadata.Parameters = parameterMetadataFromFunctionInfo(info, 1)
	return metadata
}

// reflectEnumMethod is reflect.method on an enum variant.
func (vm *VM) reflectEnumMethod(variant runtime.EnumVariant, key string) runtime.Value {
	method, ok := vm.resolveEnumMethod(variant.Enum, key)
	if !ok {
		return runtime.Null{}
	}
	name := vm.enumMethodName(method, key)
	metadata := vm.enumMethodMetadata(method, name)
	if metadata == nil {
		return runtime.Null{}
	}
	decorators := append([]runtime.DecoratorMetadata{}, metadata.Decorators...)
	return runtime.DecoratorTarget{Target: "method", Module: method.module, Decorators: decorators, Function: metadata, Callable: vm.enumMethodValue(variant, method, name)}
}

// reflectUnboundEnumMethod is reflect.method on an enum: the callable takes the variant before the declared parameters.
func (vm *VM) reflectUnboundEnumMethod(enum *runtime.EnumDef, key string) runtime.Value {
	method, ok := vm.resolveEnumMethod(enum, key)
	if !ok {
		return runtime.Null{}
	}
	name := vm.enumMethodName(method, key)
	metadata := vm.enumMethodMetadata(method, name)
	if metadata == nil {
		return runtime.Null{}
	}
	call := func(args []runtime.Value, names []string) (runtime.Value, error) {
		if len(args) > 0 && (len(names) == 0 || names[0] == "") {
			if variant, ok := args[0].(runtime.EnumVariant); ok && runtime.SameEnumDef(variant.Enum, enum) {
				if bound, ok := vm.reflectEnumMethod(variant, key).(runtime.DecoratorTarget); ok && bound.Callable != nil {
					if !native.HasNames(names) {
						return vm.callCallable(bound.Callable, args[1:])
					}
					return vm.callReflectedNamed(bound, args[1:], names[1:])
				}
			}
		}
		return nil, native.UnboundEnumReceiverError(enum.Name, name, args)
	}
	vm.noteEscape()
	callable := runtime.Function{
		Identity: runtime.NewFunctionIdentity(),
		Name:     name,
		Native: func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			return call(args, nil)
		},
		NativeNamed: func(_ *runtime.Instance, args []runtime.Value, names []string) (runtime.Value, error) {
			return call(args, names)
		},
	}
	decorators := append([]runtime.DecoratorMetadata{}, metadata.Decorators...)
	return runtime.DecoratorTarget{Target: "method", Module: method.module, Decorators: decorators, Function: metadata, Callable: callable}
}

// enumMethodName is the method's declared spelling, falling back to the name used at the call site.
func (vm *VM) enumMethodName(method enumMethod, fallback string) string {
	if info, found := vm.functionInfoIn(method.module, method.indices[0]); found {
		return info.Name[strings.LastIndexByte(info.Name, '.')+1:]
	}
	return fallback
}
