package semantic

import (
	"slices"
	"testing"

	"geblang/internal/native"
)

func TestListMethodsKeepingElementAreListMethods(t *testing.T) {
	for name := range listMethodsKeepingElement {
		if !slices.Contains(native.PrimitiveMethods["list"], name) {
			t.Errorf("%s is not a list method", name)
		}
	}
}
