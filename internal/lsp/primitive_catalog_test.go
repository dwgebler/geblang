package lsp

import (
	"sort"
	"strings"
	"testing"

	"geblang/internal/native"
)

// The LSP catalog must list every primitive method the engine exposes
// (native.PrimitiveMethods is the authoritative, runtime-guarded set),
// so completion and hover stay complete. Dispatch is case-sensitive, so
// names must match exactly.
func TestCatalogCoversPrimitiveMethods(t *testing.T) {
	missing := []string{}
	for typeName, methods := range native.PrimitiveMethods {
		for _, m := range methods {
			if _, ok := primitiveMethods[typeName][m]; !ok {
				missing = append(missing, typeName+"."+m)
			}
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Fatalf("primitive methods missing from LSP catalog (%d):\n%s",
			len(missing), strings.Join(missing, "\n"))
	}
}

// A catalogued primitive method must exist, or completion offers a call that fails.
func TestCatalogHasNoPhantomPrimitiveMethods(t *testing.T) {
	phantom := []string{}
	for typeName, methods := range primitiveMethods {
		known := map[string]bool{}
		for _, m := range native.PrimitiveMethods[typeName] {
			known[m] = true
		}
		for _, m := range native.PrimitiveConversionMethods {
			known[m] = true
		}
		for _, f := range native.PrimitiveFields[typeName] {
			known[f] = true
		}
		for name := range methods {
			if !known[name] {
				phantom = append(phantom, typeName+"."+name)
			}
		}
	}
	if len(phantom) > 0 {
		sort.Strings(phantom)
		t.Fatalf("catalogued primitive methods the engine does not have (%d):\n%s",
			len(phantom), strings.Join(phantom, "\n"))
	}
}
