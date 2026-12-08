package native

import (
	"geblang/internal/runtime"
	"testing"
)

func TestURLCatalogMatchesDictionaryFunctions(t *testing.T) {
	functions := StdlibCatalog()["url"].Functions
	registry := NewBuiltinRegistry()

	value, err := registry.Call("url", "parse", []runtime.Value{runtime.String{Value: "https://example.test/path"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := value.(runtime.Dict); !ok {
		t.Fatalf("parse returned %T", value)
	}
	output, err := registry.Call("url", "stringify", []runtime.Value{value})
	if err != nil {
		t.Fatal(err)
	}

	if output.Inspect() != "https://example.test/path" {
		t.Fatalf("round trip: %s", output.Inspect())
	}
	if functions["parse"].Result != "dict<string, any>" {
		t.Fatalf("catalog parse result: %s", functions["parse"].Result)
	}
	if len(functions["stringify"].Params) != 1 || functions["stringify"].Params[0] != "dict<string, any> parts" {
		t.Fatalf("catalog stringify parameters: %v", functions["stringify"].Params)
	}
}
