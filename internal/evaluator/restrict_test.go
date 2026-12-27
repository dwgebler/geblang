package evaluator

import (
	"io"
	"slices"
	"testing"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

func TestRestrictClassNamesMatchModuleExports(t *testing.T) {
	e := New(io.Discard)
	if err := e.ensureBuiltinTypes(); err != nil {
		t.Fatal(err)
	}

	for module := range native.NativeModuleNames {
		for name, value := range e.builtinModuleValue(module, "").Exports {
			if _, isClass := value.(*runtime.Class); isClass && !slices.Contains(nativeClassNames[module], name) {
				t.Errorf("class %s.%s is missing from nativeClassNames, so restricted mode cannot replace it", module, name)
			}
		}
	}
	for module, names := range nativeClassNames {
		for _, name := range names {
			if _, ok := e.builtinModuleValue(module, "").Exports[name].(*runtime.Class); !ok {
				t.Errorf("nativeClassNames names %s.%s, which is not an exported class", module, name)
			}
		}
	}
}
