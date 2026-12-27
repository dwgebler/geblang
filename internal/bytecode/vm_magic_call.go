package bytecode

import (
	"fmt"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// magicHookArgs shapes a call bound for a __call/__callStatic hook declared on className in module (or its ancestors).
func (vm *VM) magicHookArgs(module, className, label, name, hook string, static bool, args []runtime.Value, names []string) ([]runtime.Value, error) {
	var keys []string
	if module == vm.moduleName {
		keys = vm.OverloadSignatures(className, hook, static)
	} else if lister, ok := vm.moduleLoader.(overloadSignatureLister); ok {
		keys = lister.MethodOverloadSignatures(module, className, hook, static)
	}
	overloads := make([][]string, len(keys))
	for i, key := range keys {
		overloads[i] = native.SplitSignatureKey(key)
	}
	return native.MagicCallHookArgs(label, name, hook, overloads, args, names)
}

// callStaticMagic routes a static call the class chain does not declare to its __callStatic hook, local or inherited from another module.
func (vm *VM) callStaticMagic(instruction Instruction, ip int, classIndex int64, name string, args []runtime.Value, names []string) (int, error) {
	classInfo := &vm.curMod.Chunk.Classes[classIndex]
	fallbackIndices, local := vm.lookupStaticMethod(classInfo, "__callStatic")
	module, parentClass, boundary := vm.crossModuleBoundary(classInfo)
	if !local && (!boundary || vm.moduleLoader == nil) {
		return 0, vm.runtimeError(instruction, "unknown static method %s.%s", classInfo.Name, name)
	}
	if local && len(names) == 0 {
		plain := []runtime.Value{runtime.String{Value: name}, &runtime.List{Elements: args}}
		if functionIndex, err := vm.selectRuntimeFunction(instruction, staticOverload(classInfo.Name, "__callStatic"), fallbackIndices, plain, 0); err == nil {
			return vm.startResolved(instruction, ip, functionIndex, nil, plain, nil)
		}
	}
	hookArgs, err := vm.magicHookArgs(vm.moduleName, classInfo.Name, classInfo.Name, name, "__callStatic", true, args, names)
	if err != nil {
		return vm.throwTyped(instruction, ip, "RuntimeError", err.Error())
	}
	if local {
		functionIndex, err := vm.selectRuntimeFunction(instruction, staticOverload(classInfo.Name, "__callStatic"), fallbackIndices, hookArgs, 0)
		if err == nil {
			return vm.startResolved(instruction, ip, functionIndex, nil, hookArgs, nil)
		}
		if !boundary || vm.moduleLoader == nil || !vm.moduleLoader.MethodOverloadApplies(module, parentClass, "__callStatic", true, hookArgs, true) {
			return 0, err
		}
	}
	vm.pendingReturn = vm.returnSiteOf(instruction)
	result, found, err := vm.callInheritedStatic(module, parentClass, "__callStatic", classInfo.Name, hookArgs, nil)
	vm.pendingReturn = returnSite{}
	if !found {
		return 0, vm.runtimeError(instruction, "unknown static method %s.%s", classInfo.Name, name)
	}
	if err != nil {
		return 0, vm.callPropagate(instruction, vm.boundaryError(err, int(instruction.Line)))
	}
	vm.push(result)
	return ip, nil
}

// callLocalMagic runs the instance's __call hook with shaped args, trying a cross-module ancestor's overloads when the local ones do not accept them.
func (vm *VM) callLocalMagic(instruction Instruction, ip int, classInfo *ClassInfo, instance *runtime.Instance, hookArgs []runtime.Value) (int, error) {
	hookIndices, local := vm.lookupMethodLower(classInfo, "__call")
	if !local {
		return vm.callForeignMagic(instruction, ip, instance, "__call", hookArgs, nil)
	}
	functionIndex, err := vm.selectRuntimeFunction(instruction, receiverOverload(instance, "__call"), hookIndices, hookArgs, 1)
	if err == nil {
		return vm.startResolved(instruction, ip, functionIndex, instance, append([]runtime.Value{instance}, hookArgs...), nil)
	}
	if module, parentClass, boundary := vm.crossModuleBoundary(classInfo); boundary && vm.moduleLoader != nil && vm.moduleLoader.MethodOverloadApplies(module, parentClass, "__call", false, hookArgs, true) {
		vm.pendingReturn, vm.classLabelHandoff = vm.returnSiteOf(instruction), instance.Class.Name
		result, perr := vm.moduleLoader.CallParentInModule(module, parentClass, "__call", instance, hookArgs, vm)
		vm.pendingReturn, vm.classLabelHandoff = returnSite{}, ""
		if perr != nil {
			return vm.propagateModuleError(instruction, ip, perr)
		}
		vm.push(result)
		return ip, nil
	}
	return 0, err
}

// callStaticHook sends a static call classInfo's chain does not declare to its __callStatic hook, local or inherited from another module.
func (vm *VM) callStaticHook(classInfo *ClassInfo, label, name string, args []runtime.Value, names []string) (runtime.Value, error) {
	if fallback, ok := vm.lookupStaticMethod(classInfo, "__callStatic"); ok {
		callArgs, err := vm.magicHookArgs(vm.moduleName, classInfo.Name, label, name, "__callStatic", true, args, names)
		if err != nil {
			return nil, err
		}
		functionIndex, err := vm.selectRuntimeFunction(Instruction{}, staticOverload(classInfo.Name, "__callStatic"), fallback, callArgs, 0)
		if err == nil {
			return vm.callStaticFunction(functionIndex, callArgs)
		}
		if module, parentClass, boundary := vm.crossModuleBoundary(classInfo); !boundary || vm.moduleLoader == nil || !vm.moduleLoader.MethodOverloadApplies(module, parentClass, "__callStatic", true, callArgs, true) {
			return nil, err
		}
	}
	if module, parentClass, boundary := vm.crossModuleBoundary(classInfo); boundary && vm.moduleLoader != nil && len(vm.OverloadSignatures(classInfo.Name, "__callStatic", true)) > 0 {
		callArgs, err := vm.magicHookArgs(vm.moduleName, classInfo.Name, label, name, "__callStatic", true, args, names)
		if err != nil {
			return nil, err
		}
		if result, found, err := vm.callInheritedStatic(module, parentClass, "__callStatic", label, callArgs, nil); found {
			return result, err
		}
	}
	return nil, fmt.Errorf("unknown static method %s.%s", label, name)
}
