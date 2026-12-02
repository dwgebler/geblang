package bytecode

import (
	"sync"
	"sync/atomic"

	"geblang/internal/runtime"
)

// decoratedConstructor returns the wrapper a constructor overload's callable decorators produced.
func (vm *VM) decoratedConstructor(functionIndex int64) (runtime.Value, bool, error) {
	if functionIndex < 0 || int(functionIndex) >= len(vm.curMod.Chunk.Functions) || len(vm.curMod.Chunk.Functions[functionIndex].Decorators) == 0 {
		return nil, false, nil
	}
	if err := vm.ensureCallableDecorators(); err != nil {
		return nil, false, err
	}
	decorated, ok := vm.decoratedFuncs[functionIndex]
	return decorated, ok, nil
}

// runDecoratedConstructor runs the implicit parent constructor ahead of the wrapper, as the evaluator does; the wrapper's result is discarded.
func (vm *VM) runDecoratedConstructor(classInfo *ClassInfo, functionIndex int64, decorated runtime.Value, args []runtime.Value, instance *runtime.Instance, line int32) error {
	if vm.curMod.Chunk.Functions[functionIndex].ImplicitParentCall {
		if err := vm.runImplicitParentConstructor(classInfo, instance, line); err != nil {
			return err
		}
		defer markImplicitParentDone(instance)()
	}
	_, err := vm.callDecoratedMethod(functionIndex, decorated, args, instance)
	return err
}

// runImplicitParentConstructor does synchronously what a constructor's automatic parent() prologue does.
func (vm *VM) runImplicitParentConstructor(classInfo *ClassInfo, instance *runtime.Instance, line int32) error {
	if isBuiltinErrorClass(classInfo.ParentName) {
		return nil
	}
	if classInfo.ParentIndex < 0 || int(classInfo.ParentIndex) >= len(vm.curMod.Chunk.Classes) {
		module, parentClass, ok := splitQualifiedClassName(classInfo.ParentName)
		if !ok || vm.moduleLoader == nil {
			return nil
		}
		if _, err := vm.moduleLoader.LoadModule(module, module); err != nil {
			return err
		}
		if _, err := vm.moduleLoader.CallParentInModule(module, parentClass, parentClass, instance, nil, vm); err != nil {
			return vm.boundaryError(err, int(line))
		}
		for _, f := range vm.moduleLoader.ImmutableFieldsForModuleClass(module, parentClass) {
			instance.LockField(f)
		}
		return nil
	}
	parent := &vm.curMod.Chunk.Classes[classInfo.ParentIndex]
	if len(parent.ConstructorIndices) == 0 {
		if err := vm.constructAbove(parent, instance, line, true); err != nil {
			return err
		}
	} else {
		instruction := Instruction{Line: line}
		functionIndex, err := vm.selectRuntimeFunction(instruction, plainOverload(parent.Name), parent.ConstructorIndices, nil, 1)
		if err != nil {
			return err
		}
		if err := vm.checkClassConstraints(instruction, parent, instance.TypeBindings); err != nil {
			return err
		}
		if err := vm.runConstructorOverload(parent, functionIndex, nil, instance, line); err != nil {
			return err
		}
	}
	for _, f := range parent.ImmutableFields {
		instance.LockField(f)
	}
	return nil
}

// runConstructorOverload runs one selected constructor overload on instance synchronously, through its decorators when it has any.
func (vm *VM) runConstructorOverload(classInfo *ClassInfo, functionIndex int64, args []runtime.Value, instance *runtime.Instance, line int32) error {
	decorated, ok, err := vm.decoratedConstructor(functionIndex)
	if err != nil {
		return err
	}
	if ok {
		return vm.runDecoratedConstructor(classInfo, functionIndex, decorated, args, instance, line)
	}
	saved := vm.hofCallLine
	vm.hofCallLine = int(line)
	_, err = vm.callBytecodeInline(functionIndex, append([]runtime.Value{instance}, args...))
	vm.hofCallLine = saved
	return err
}

// implicitParentDone holds instances whose decorated constructor already ran the parent; process-wide because the wrapper may run the body on another VM.
var (
	implicitParentDone      sync.Map
	implicitParentDoneCount atomic.Int32
)

func markImplicitParentDone(instance *runtime.Instance) func() {
	if _, had := implicitParentDone.LoadOrStore(instance, true); had {
		return func() {}
	}
	implicitParentDoneCount.Add(1)
	return func() {
		implicitParentDone.Delete(instance)
		implicitParentDoneCount.Add(-1)
	}
}

// skipImplicitParentCall reports whether a parent() prologue belongs to a decorated constructor whose parent already ran.
func skipImplicitParentCall(instance *runtime.Instance) bool {
	if implicitParentDoneCount.Load() == 0 {
		return false
	}
	_, ok := implicitParentDone.Load(instance)
	return ok
}

// constructDecorated finishes a construction whose selected constructor is wrapped by decorators.
func (vm *VM) constructDecorated(instruction Instruction, ip int, classInfo *ClassInfo, plan *constructPlan, freezes bool, functionIndex int64, decorated runtime.Value, args []runtime.Value, instance *runtime.Instance) (int, error) {
	vm.pendingTypeBindings = nil
	if err := vm.runDecoratedConstructor(classInfo, functionIndex, decorated, args, instance, instruction.Line); err != nil {
		return vm.propagateDecoratedCallbackError(instruction, ip, err, vm.curMod.Chunk.Functions[functionIndex].Name)
	}
	if err := vm.checkClassConstraints(instruction, classInfo, instance.TypeBindings); err != nil {
		return 0, err
	}
	if plan.extendsError {
		msg := ""
		if m, ok := instance.Fields["__parentMsg"].(runtime.String); ok {
			msg = m.Value
		}
		delete(instance.Fields, "__parentMsg")
		var fields map[string]runtime.Value
		if len(instance.Fields) > 0 {
			fields = instance.Fields
		}
		vm.push(runtime.Error{Class: classInfo.Name, Message: msg, Fields: fields, Parents: vm.errorParentChain(classInfo)})
		return ip, nil
	}
	if classInfo.DestructorIndex >= 0 {
		vm.trackDestructible(instance)
	}
	if freezes {
		instance.Frozen = true
	}
	for _, f := range classInfo.ImmutableFields {
		instance.LockField(f)
	}
	vm.push(instance)
	return ip, nil
}
