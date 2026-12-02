package runtime

import (
	"testing"

	"geblang/internal/ast"
)

func TestRuntimeBuiltinTypeNamesAreCanonical(t *testing.T) {
	for name := range builtinTypeNames {
		if !ast.IsBuiltinTypeName(name) {
			t.Errorf("runtime built-in type %q is missing from ast.IsBuiltinTypeName", name)
		}
	}
	for _, name := range ast.BuiltinTypeNames() {
		if !IsBuiltinTypeName(name) && name != "callable" && name != "function" {
			t.Errorf("canonical built-in type %q is not recognised by runtime.IsBuiltinTypeName", name)
		}
	}
}
