package runtime

import (
	"reflect"
	"testing"

	"geblang/internal/ast"
)

func TestCloneInterfaceCopiesEveryField(t *testing.T) {
	parent := &Interface{Name: "Base", Module: "m"}
	iface := &Interface{
		Env:                  NewEnvironment(),
		DefinitionPath:       "m.gb",
		DefinitionLine:       7,
		DefinitionColumn:     3,
		Name:                 "Shape",
		Doc:                  "doc",
		Module:               "m",
		TypeParameters:       []string{"T"},
		Parents:              []*Interface{parent},
		ParentArguments:      [][]string{{"T"}},
		ParentArgumentsShown: [][]string{{"T"}},
		Methods:              []*ast.FunctionSignature{{}},
		Defaults:             []*ast.FunctionStatement{{}},
		Fields:               []*ast.DeclarationStatement{{}},
	}
	original := reflect.ValueOf(iface).Elem()
	for i := 0; i < original.NumField(); i++ {
		if original.Field(i).IsZero() {
			t.Fatalf("fixture leaves Interface.%s unset; set it so the clone check covers it", original.Type().Field(i).Name)
		}
	}
	if CloneValue(iface) != Value(iface) || CloneSnapshot(iface) != Value(iface) {
		t.Fatal("value clones must keep interface identity")
	}
	cloned := newCloneState().cloneInterface(iface)
	if cloned == iface {
		t.Fatal("isolation clone shared the interface")
	}
	copied := reflect.ValueOf(cloned).Elem()
	for i := 0; i < copied.NumField(); i++ {
		if copied.Field(i).IsZero() {
			t.Fatalf("cloned interface lost Interface.%s", copied.Type().Field(i).Name)
		}
	}
	if cloned.DefinitionLine != 7 || cloned.DefinitionColumn != 3 || len(cloned.Defaults) != 1 || len(cloned.Fields) != 1 {
		t.Fatalf("clone = %+v", cloned)
	}
	if cloned.Parents[0] == parent || cloned.Parents[0].Name != "Base" {
		t.Fatalf("parent not cloned: %+v", cloned.Parents[0])
	}
}
