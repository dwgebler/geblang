package runtime

import (
	"reflect"
	"sync"
	"testing"

	"geblang/internal/ast"
)

func TestCloneClassPreservesPublicMetadata(t *testing.T) {
	env := NewEnvironment()
	decorator := ast.Decorator{Name: &ast.Identifier{Value: "Label"}}
	cls := &Class{
		Name: "Child", Doc: "documented", Module: "fixture", DefinitionModule: "fixture", DefinitionPath: "fixture.gb",
		DefinitionLine: 7, DefinitionColumn: 3, Parent: &Class{Name: "Parent", Declared: true},
		ParentArguments: []string{"string"}, ParentType: "Parent<string>", Implements: []*Interface{{Name: "Shape"}},
		ImplementsArguments: [][]string{{"string"}}, TypeParameters: []string{"T"},
		TypeParamConstraints: map[string]*ast.TypeRef{"T": {Name: "string"}},
		Decorators:           []ast.Decorator{decorator}, Fields: []Field{{Name: "value", Type: &ast.TypeRef{Name: "string"}}},
		Methods:               map[string][]Function{"own": {{Name: "own", Env: env}}},
		StaticMethods:         map[string][]Function{"static": {{Name: "static", Env: env}}},
		MethodMetadata:        map[string][]FunctionMetadata{"own": {{Name: "own"}}},
		StaticMetadata:        map[string][]FunctionMetadata{"static": {{Name: "static"}}},
		StaticValues:          map[string]Value{"counter": SmallInt{Value: 1}},
		StaticTypes:           map[string]*ast.TypeRef{"counter": {Name: "int"}},
		StaticFieldDecorators: map[string][]ast.Decorator{"counter": {decorator}},
		FieldChecks:           &sync.Map{}, Constructors: []Function{{Name: "Child", Env: env}},
		Destructor: &Function{Name: "~Child", Env: env}, DestructorCallsParent: true, Env: env, Immutable: true, Declared: true, OpensCursors: true,
		ImmutableFields: []string{"value"}, TypeNamed: func(string) bool { return false },
		SkippedFields: map[FieldAt]bool{{Depth: 1, Name: "value"}: true}, SetOnceFields: []string{"value"},
	}
	original := reflect.ValueOf(cls).Elem()
	for i := 0; i < original.NumField(); i++ {
		if original.Type().Field(i).IsExported() && original.Field(i).IsZero() {
			t.Fatalf("fixture leaves Class.%s unset", original.Type().Field(i).Name)
		}
	}

	if CloneSnapshot(cls) != Value(cls) || CloneValue(cls) != Value(cls) {
		t.Fatal("value clones must keep class identity")
	}
	copied := newCloneState().cloneClass(cls)

	value := reflect.ValueOf(copied).Elem()
	for i := 0; i < value.NumField(); i++ {
		if value.Type().Field(i).IsExported() && value.Field(i).IsZero() {
			t.Fatalf("clone lost Class.%s", value.Type().Field(i).Name)
		}
	}
	if copied == cls || copied.Env == env || copied.Destructor == cls.Destructor || copied.FieldChecks == cls.FieldChecks {
		t.Fatal("mutable class state was not isolated")
	}
	if copied.Decorators[0].Name.Value != "Label" || !copied.Declared || !copied.Immutable {
		t.Fatal("class policy metadata changed")
	}
}
