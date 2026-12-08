package native

import (
	"slices"
	"testing"
)

func TestReflectExportsTakesModuleValue(t *testing.T) {
	functions := StdlibCatalog()["reflect"].Functions
	module, ok := functions["module"]
	if !ok {
		t.Fatalf("reflect.module missing from catalog")
	}
	exports, ok := functions["exports"]
	if !ok {
		t.Fatalf("reflect.exports missing from catalog")
	}
	want := []string{module.Result + " module"}
	if !slices.Equal(exports.Params, want) {
		t.Fatalf("reflect.exports params = %q, want %q", exports.Params, want)
	}
}
