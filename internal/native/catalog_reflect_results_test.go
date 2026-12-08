package native

import "testing"

func TestReflectNameListResultTypes(t *testing.T) {
	want := map[string]string{
		"methods":          "list<string>",
		"staticMethods":    "list<string>",
		"interfaces":       "list<string>",
		"interfaceParents": "list<string>",
		"parent":           "?string",
	}
	functions := StdlibCatalog()["reflect"].Functions
	for name, result := range want {
		doc, ok := functions[name]
		if !ok {
			t.Fatalf("reflect.%s missing from catalog", name)
		}
		if doc.Result != result {
			t.Fatalf("reflect.%s result = %q, want %q", name, doc.Result, result)
		}
	}
}
