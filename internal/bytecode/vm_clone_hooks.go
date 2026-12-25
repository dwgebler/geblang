package bytecode

import (
	"fmt"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

const cloneHookName = "__clone"

// copyHooks runs __clone on the copies clone.deep and deepCopy() make and tracks destructible copies.
func (vm *VM) copyHooks() *runtime.CopyHooks {
	return &runtime.CopyHooks{
		Inspect: func(sample *runtime.Instance) (bool, bool) {
			_, hook := vm.cloneHookValue(sample)
			return hook, vm.classDestructible(sample.Class)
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
		Track: func(copy *runtime.Instance) { vm.lifetime.Track(copy) },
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
