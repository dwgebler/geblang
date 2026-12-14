package native

import "testing"

func TestHandleKinds_Names_AreUniqueAndDocumented(t *testing.T) {
	// Arrange
	seen := map[string]HandleKind{}

	for _, kind := range HandleKinds {
		// Act
		previous, duplicate := seen[kind.Name]
		seen[kind.Name] = kind

		// Assert
		if duplicate {
			t.Errorf("%s and %s share the bare name a NativeObject is matched by", previous, kind)
		}
		if handleDocs[kind] == "" {
			t.Errorf("%s has no catalog description", kind)
		}
		if !IsKnownBuiltinMember(kind.Module, kind.Name) {
			t.Errorf("%s is not nameable as a type of its module", kind)
		}
	}
}
