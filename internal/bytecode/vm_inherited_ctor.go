package bytecode

import (
	"geblang/internal/runtime"
)

// constructFrom runs the nearest constructor at or above classInfo that takes no arguments; one requiring arguments is skipped.
func (vm *VM) constructFrom(classInfo *ClassInfo, instance *runtime.Instance, line int32, inline bool) error {
	if len(classInfo.ConstructorIndices) == 0 {
		return vm.constructAbove(classInfo, instance, line, inline)
	}
	functionIndex, err := vm.selectRuntimeFunction(Instruction{}, plainOverload(classInfo.Name), classInfo.ConstructorIndices, nil, 1)
	if err != nil {
		return nil
	}
	if decorated, ok, derr := vm.decoratedConstructor(functionIndex); derr != nil {
		return derr
	} else if ok {
		err = vm.runDecoratedConstructor(classInfo, functionIndex, decorated, nil, instance, line)
	} else if inline {
		saved, pending := vm.hofCallLine, vm.pendingTypeBindings
		vm.hofCallLine, vm.pendingTypeBindings = int(line), vm.parentTypeBindings(classInfo, instance)
		_, err = vm.callBytecodeInline(functionIndex, []runtime.Value{instance})
		vm.hofCallLine, vm.pendingTypeBindings = saved, pending
	} else {
		_, err = vm.callConstructorBound(functionIndex, []runtime.Value{instance}, vm.parentTypeBindings(classInfo, instance))
	}
	if err != nil {
		return err
	}
	instance.LockFields(vm.setOnceOf(classInfo, instance))
	return nil
}

// setOnceOf names the set-once fields that classInfo's constructor locks on instance when it returns.
func (vm *VM) setOnceOf(classInfo *ClassInfo, instance *runtime.Instance) []string {
	return instance.SetOnceIn(classInfo.ImmutableFields, func(c *runtime.Class) bool {
		return c.Name == classInfo.Name && c.Module == vm.moduleName
	})
}

// lockModuleFields is setOnceOf for a parent class of another module, locking at once.
func (vm *VM) lockModuleFields(instance *runtime.Instance, module, class string) {
	instance.LockFields(instance.SetOnceIn(vm.moduleLoader.ImmutableFieldsForModuleClass(module, class), func(c *runtime.Class) bool {
		return c.Name == class && c.Module == module
	}))
}

// constructAbove runs the inherited zero-argument constructor of a class that declares none.
func (vm *VM) constructAbove(classInfo *ClassInfo, instance *runtime.Instance, line int32, inline bool) error {
	if classInfo.ParentIndex >= 0 && int(classInfo.ParentIndex) < len(vm.curMod.Chunk.Classes) {
		return vm.constructFrom(&vm.curMod.Chunk.Classes[classInfo.ParentIndex], instance, line, inline)
	}
	module, parentClass, ok := splitQualifiedClassName(classInfo.ParentName)
	if classInfo.ParentIndex >= 0 || !ok || vm.moduleLoader == nil {
		return nil
	}
	if _, err := vm.moduleLoader.LoadModule(module, module); err != nil {
		return err
	}
	err := vm.moduleLoader.CallInheritedConstructorInModule(module, parentClass, instance, vm)
	if err != nil && inline {
		return vm.boundaryError(err, int(line))
	}
	return err
}

// ConstructInheritedFrom is the loader entry for an inherited constructor declared in this module.
func (vm *VM) ConstructInheritedFrom(className string, instance *runtime.Instance) error {
	classInfo, ok := vm.classInfo(className)
	if !ok {
		return nil
	}
	return vm.constructFrom(&*classInfo, instance, 0, false)
}
