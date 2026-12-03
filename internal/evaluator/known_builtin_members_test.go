package evaluator

import (
	"testing"

	"geblang/internal/native"
)

// The VM compiles a call to a pure module member outside native.IsKnownBuiltinMember into an unknown-function error.
func TestKnownBuiltinMembersCoverPureModules(t *testing.T) {
	for module, members := range NativeModuleSymbols() {
		if !native.IsPureBuiltinModule(module) || native.IsStatefulBytecodeBuiltinModule(module) {
			continue
		}
		for name := range members {
			if !native.IsKnownBuiltinMember(module, name) {
				t.Errorf("%s.%s is an engine member but not native.IsKnownBuiltinMember", module, name)
			}
		}
	}
}
