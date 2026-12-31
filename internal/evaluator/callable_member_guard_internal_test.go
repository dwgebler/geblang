package evaluator

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

// check rejects every method call on these members except __invoke, so a member holding an object would raise false errors.
func TestCallableMembersAreFunctionsOrClassesWithoutStatics(t *testing.T) {
	e := New(io.Discard)
	if err := e.installBuiltinTypes(runtime.NewEnvironment()); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for module := range native.NativeModuleNames {
		for name := range e.builtins[module] {
			if native.IsCallableMember(module, name) {
				checked++
			}
		}
		for name, value := range e.builtinModuleValue(module, "").Exports {
			if !native.IsCallableMember(module, name) {
				continue
			}
			checked++
			switch value := value.(type) {
			case *runtime.Class:
				if len(value.StaticMethods) > 0 {
					t.Errorf("%s.%s has static methods %v", module, name, value.StaticMethods)
				}
			case *runtime.Interface, runtime.Function:
			default:
				t.Errorf("%s.%s is a %T", module, name, value)
			}
		}
	}
	if checked < 900 {
		t.Fatalf("only %d members checked", checked)
	}
}

func TestSourceNamedModulesMatchTheStandardLibrary(t *testing.T) {
	found := map[string]struct{}{}
	for module := range native.NativeModuleNames {
		path := filepath.Join("..", "..", "stdlib", filepath.FromSlash(strings.ReplaceAll(module, ".", "/"))+".gb")
		if _, err := os.Stat(path); err == nil {
			found[module] = struct{}{}
		}
	}
	if !reflect.DeepEqual(found, native.SourceNamedModules) {
		t.Fatalf("stdlib has %v, SourceNamedModules has %v", found, native.SourceNamedModules)
	}
}
