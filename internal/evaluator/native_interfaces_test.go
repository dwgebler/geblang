package evaluator

import (
	"os"
	"slices"
	"testing"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

func TestNativeInterfaceExportsMatchModuleInterfaces(t *testing.T) {
	e := New(os.NewFile(0, os.DevNull))
	_ = e.installBuiltinTypes(runtime.NewEnvironment())
	for module := range native.NativeModuleNames {
		var exported []string
		for name, value := range e.builtinModuleValue(module, "").Exports {
			if _, ok := value.(*runtime.Interface); ok {
				exported = append(exported, name)
			}
		}
		var listed []string
		for name, iface := range native.ModuleInterfaces(module) {
			if value, _ := e.builtinModuleValue(module, "").Export(name); value != iface {
				t.Errorf("%s.%s is not the native.ModuleInterfaces value", module, name)
			}
			listed = append(listed, name)
		}
		slices.Sort(exported)
		slices.Sort(listed)
		if !slices.Equal(exported, listed) {
			t.Errorf("%s exports interfaces %v, native.ModuleInterfaces lists %v", module, exported, listed)
		}
	}
}
