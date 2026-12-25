package bytecode

import (
	"fmt"

	"geblang/internal/runtime"
)

// parentDestructorArgs in place of OpCallParentConstructor's argument count makes it run the parent's destructor.
const parentDestructorArgs = -1

// destructible reports whether info, a class of chunk, or one of its ancestors declares a destructor.
func (vm *VM) destructible(info *ClassInfo, chunk *Chunk) bool {
	// The depth bound stops a malformed cyclic chain.
	for depth := 0; depth < 256; depth++ {
		if info.DestructorIndex >= 0 {
			return true
		}
		if info.ParentIndex >= 0 && int(info.ParentIndex) < len(chunk.Classes) {
			info = &chunk.Classes[info.ParentIndex]
			continue
		}
		module, name, ok := splitQualifiedClassName(info.ParentName)
		if !ok {
			return false
		}
		if info, chunk, ok = vm.foreignClassInfo(module, name); !ok {
			return false
		}
	}
	return false
}

func (vm *VM) classDestructible(class *runtime.Class) bool {
	if class == nil {
		return false
	}
	if class.Module == vm.moduleName || vm.moduleLoader == nil {
		info, ok := vm.classInfo(class.Name)
		return ok && vm.destructible(info, &vm.curMod.Chunk)
	}
	info, chunk, ok := vm.foreignClassInfo(class.Module, class.Name)
	return ok && vm.destructible(info, chunk)
}

// destroy runs the destructors of instance from module's class name upwards. Called from line it runs this module's on this VM, so their static writes persist; line 0 means no calling code.
func (vm *VM) destroy(module, name string, instance *runtime.Instance, line int) runtime.DestructorFailures {
	if module != vm.moduleName && vm.moduleLoader != nil {
		return vm.destroyInModule(module, name, instance, line)
	}
	info, ok := vm.classInfo(name)
	if !ok {
		return runtime.DestructorFailures{{Class: name, Err: fmt.Errorf("class %s is not defined", name)}}
	}
	return vm.RunDestructors(info, instance, line)
}

func (vm *VM) destroyInModule(module, name string, instance *runtime.Instance, line int) runtime.DestructorFailures {
	saved := vm.callSiteLine
	vm.callSiteLine = line
	failures := vm.moduleLoader.CallModuleDestructors(module, name, instance, vm)
	vm.callSiteLine = saved
	if line > 0 {
		for i := range failures {
			failures[i].Err = vm.boundaryError(failures[i].Err, line)
		}
	}
	return failures
}

// RunDestructors runs the destructor of info and, unless it calls parent() itself, those above it; each runs whatever the ones before raised.
func (vm *VM) RunDestructors(info *ClassInfo, instance *runtime.Instance, line int) runtime.DestructorFailures {
	savedNative, savedCall := vm.hofCallLine, vm.callSiteLine
	vm.hofCallLine, vm.callSiteLine = line, line
	defer func() { vm.hofCallLine, vm.callSiteLine = savedNative, savedCall }()
	var failures runtime.DestructorFailures
	if index := info.DestructorIndex; index >= 0 {
		if _, err := vm.CallDestructor(index, instance, line > 0); err != nil {
			if line > 0 {
				err = vm.boundaryError(err, line)
			}
			failures = append(failures, runtime.DestructorFailure{Class: info.Name, Err: err})
		}
		if !vm.curMod.Chunk.Functions[index].ImplicitParentCall {
			return failures
		}
	}
	return append(failures, vm.runParentDestructors(info, instance, line)...)
}

func (vm *VM) runParentDestructors(info *ClassInfo, instance *runtime.Instance, line int) runtime.DestructorFailures {
	classes := vm.curMod.Chunk.Classes
	if info.ParentIndex >= 0 && int(info.ParentIndex) < len(classes) {
		return vm.RunDestructors(&classes[info.ParentIndex], instance, line)
	}
	module, name, ok := splitQualifiedClassName(info.ParentName)
	if !ok {
		return nil
	}
	parent, chunk, ok := vm.foreignClassInfo(module, name)
	if !ok || !vm.destructible(parent, chunk) {
		return nil
	}
	return vm.destroyInModule(module, name, instance, line)
}

// settleDestructors returns the error to raise from failures and prints the others.
func (vm *VM) settleDestructors(failures runtime.DestructorFailures) error {
	raised, contained := failures.Outcome()
	for _, failure := range contained {
		vm.reportDestructorFailure(failure)
	}
	return raised
}

func (vm *VM) reportDestructorFailure(failure runtime.DestructorFailure) {
	fmt.Fprintln(vm.destructorStderr(), runtime.RenderDestructorFailure(failure.Class, destructorFailure(failure.Err)))
}

// callParentDestructor runs an explicit parent() written in a destructor of class classIndex.
func (vm *VM) callParentDestructor(instruction Instruction, ip int, classIndex int64) (int, error) {
	instance, _, err := vm.popInstanceAndArgs(instruction, 0)
	if err != nil {
		return 0, err
	}
	failures := vm.runParentDestructors(&vm.curMod.Chunk.Classes[classIndex], instance, int(instruction.Line))
	if err := vm.settleDestructors(failures); err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	vm.push(runtime.Null{})
	return ip, nil
}
