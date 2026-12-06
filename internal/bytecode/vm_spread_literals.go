package bytecode

import (
	"geblang/internal/native"
	"geblang/internal/runtime"
)

func (vm *VM) dictSpread(instruction Instruction) error {
	src, err := vm.pop()
	if err != nil {
		return vm.runtimeError(instruction, "%s", err.Error())
	}
	target, err := vm.pop()
	if err != nil {
		return vm.runtimeError(instruction, "%s", err.Error())
	}
	dst, ok := target.(runtime.Dict)
	if !ok {
		return vm.fatalError(instruction, "dict-spread target is not a dict")
	}
	srcDict, ok := src.(runtime.Dict)
	if !ok {
		return vm.runtimeError(instruction, "dict literal spread source must be dict, got %s", src.TypeName())
	}
	srcDict.ForEachEntry(func(k string, entry runtime.DictEntry) bool {
		dst.PutEntry(k, runtime.DictEntry{Key: entry.Key, Value: entry.Value})
		return true
	})
	vm.push(dst)
	return nil
}

func (vm *VM) setSpread(instruction Instruction) error {
	src, err := vm.pop()
	if err != nil {
		return vm.runtimeError(instruction, "%s", err.Error())
	}
	target, err := vm.pop()
	if err != nil {
		return vm.runtimeError(instruction, "%s", err.Error())
	}
	dst, ok := target.(runtime.Set)
	if !ok {
		return vm.fatalError(instruction, "set-spread target is not a set")
	}
	switch s := src.(type) {
	case runtime.Set:
		for k, entry := range s.Elements {
			dst.Elements[k] = entry
		}
	case *runtime.List:
		for _, v := range s.Elements {
			k, err := native.DictKeyChecked(v)
			if err != nil {
				return vm.callPropagate(instruction, err)
			}
			dst.Elements[k] = runtime.SetEntry{Value: v}
		}
	default:
		return vm.runtimeError(instruction, "set literal spread source must be set or list, got %s", src.TypeName())
	}
	vm.push(dst)
	return nil
}
