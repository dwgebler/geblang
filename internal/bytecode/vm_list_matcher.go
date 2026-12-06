package bytecode

import (
	"geblang/internal/native"
	"geblang/internal/runtime"
)

func (vm *VM) listMatcher() native.Matcher {
	return native.Matcher{Equal: vm.deepEqual, HasEq: func(instance *runtime.Instance) bool {
		return vm.hasInstanceMethod(instance, "__eq") || vm.hasForeignMagic(instance, "__eq")
	}}
}
