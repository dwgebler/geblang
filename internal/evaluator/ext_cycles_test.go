package evaluator

import (
	"strings"
	"testing"

	"geblang/internal/runtime"
)

func TestExtMarshalValue_CyclicList_ReturnsError(t *testing.T) {
	// Arrange
	items := &runtime.List{Elements: []runtime.Value{runtime.SmallInt{Value: 1}}}
	items.Elements = append(items.Elements, items)
	var slots [][]byte

	// Act
	_, err := extMarshalValue(items, &slots)

	// Assert
	if err == nil || !strings.Contains(err.Error(), "extension: cyclic value") {
		t.Fatalf("err = %v, want a cyclic value error", err)
	}
}
