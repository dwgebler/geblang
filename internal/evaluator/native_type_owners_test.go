package evaluator

import (
	"io"
	"testing"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

func TestNativeTypeOwners_MatchTheModulesThatExportThem(t *testing.T) {
	e := New(io.Discard)
	if err := e.installBuiltinTypes(runtime.NewEnvironment()); err != nil {
		t.Fatal(err)
	}
	for module := range native.NativeModuleNames {
		for name, value := range e.builtinModuleValue(module, "").Exports {
			declaring := ""
			switch v := value.(type) {
			case *runtime.Class:
				declaring = v.DeclaringModule()
			case *runtime.Interface:
				declaring = v.Module
			default:
				continue
			}
			if declaring != module {
				t.Errorf("%s.%s declares module %q", module, name, declaring)
			}
			if !native.IsNativeType(module, name) {
				t.Errorf("%s.%s is missing from native.importedClassTypes", module, name)
			}
		}
	}
	for name, modules := range native.AmbientTypeOwners() {
		for _, module := range modules {
			if _, ok := e.NativeMemberValue(module, name); !ok {
				t.Errorf("%s.%s is in the native type table but the module does not export it", module, name)
			}
		}
	}
}
