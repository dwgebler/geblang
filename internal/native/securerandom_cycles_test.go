package native

import (
	"testing"

	"geblang/internal/runtime"
)

func TestMakeMessage_CyclicArgument_EncodesWithoutRecursing(t *testing.T) {
	// Arrange
	items := &runtime.List{Elements: []runtime.Value{runtime.SmallInt{Value: 1}}}
	items.Elements = append(items.Elements, items)

	// Act
	msg, err := makeMessage("seed", 1, "bytes", []runtime.Value{items})

	// Assert
	if err != nil {
		t.Fatalf("makeMessage: %v", err)
	}
	if msg != `{"clientSeed":"seed","nonce":1,"method":"bytes","args":[null]}` {
		t.Fatalf("message = %s", msg)
	}
}
