package bytecode

import (
	"fmt"
	"strings"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

const cloneHookName = "__clone"

// copyHooks runs __clone on the copies clone.deep and deepCopy() make and tracks destructible copies.
func (vm *VM) copyHooks() *runtime.CopyHooks {
	return &runtime.CopyHooks{
		Inspect: func(sample *runtime.Instance) (bool, bool) {
			_, hook := vm.cloneHookValue(sample)
			return hook, vm.copyIsDestructible(sample.Class)
		},
		Invoke: func(copy, original *runtime.Instance) error {
			hook, ok := vm.cloneHookValue(copy)
			if !ok {
				return nil
			}
			var args []runtime.Value
			if hook.Metadata != nil && len(hook.Metadata.Parameters) > 0 {
				args = []runtime.Value{original}
			}
			_, err := vm.callCallable(hook, args)
			return err
		},
		Track: vm.trackDestructible,
	}
}

func (vm *VM) cloneHookValue(instance *runtime.Instance) (runtime.Function, bool) {
	if instance == nil || instance.Class == nil || native.IsNativeModule(instance.Class.Module) {
		return runtime.Function{}, false
	}
	value, ok := vm.instanceMethodValue(instance, cloneHookName)
	if !ok {
		return runtime.Function{}, false
	}
	fn, ok := value.(runtime.Function)
	return fn, ok
}

// copyIsDestructible reports whether class declares a destructor, as construction does before tracking an instance.
func (vm *VM) copyIsDestructible(class *runtime.Class) bool {
	if class == nil {
		return false
	}
	if class.Module == vm.moduleName {
		info, ok := vm.classInfo(class.Name)
		return ok && info.DestructorIndex >= 0
	}
	if vm.moduleLoader == nil {
		return false
	}
	chunk, ok := vm.moduleLoader.ModuleChunk(class.Module)
	if !ok {
		return false
	}
	for i := range chunk.Classes {
		if strings.EqualFold(chunk.Classes[i].Name, class.Name) {
			return chunk.Classes[i].DestructorIndex >= 0
		}
	}
	return false
}

// deepCopyMethod runs a collection's deepCopy() through this VM's copy hooks.
func (vm *VM) deepCopyMethod(receiver runtime.Value, name string, args []runtime.Value) (runtime.Value, bool, error) {
	if name != "deepCopy" {
		return nil, false, nil
	}
	switch receiver.(type) {
	case *runtime.List, runtime.Dict, runtime.Set:
	default:
		return nil, false, nil
	}
	if len(args) != 0 {
		return nil, true, fmt.Errorf("%s.deepCopy expects no arguments", receiver.TypeName())
	}
	result, err := native.DeepCopy(vm.natives.ConversionContext(), receiver)
	return result, true, err
}
