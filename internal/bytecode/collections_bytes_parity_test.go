package bytecode_test

import "testing"

func TestParityCollectionsBytes_LengthIsEmptyContains_MatchEvaluator(t *testing.T) {
	// Arrange
	source := `import io;
import bytes;
import collections;

class Box {
    bytes data;
    func Box(bytes data) {
        this.data = data;
    }
    func size(): int {
        return collections.length(this.data);
    }
}

let b = bytes.fromString("abc");
let empty = bytes.fromString("");
io.println("${collections.length(b)} ${collections.isEmpty(b)} ${collections.isEmpty(empty)}");
io.println("${collections.contains(b, bytes.fromString("bc"))} ${collections.contains(b, bytes.fromString("ca"))}");
let lengthOf = collections.length;
io.println("${lengthOf(b)} ${Box(b).size()}");
try {
    collections.contains(b, "b");
} catch (Error e) {
    io.println("needle rejected");
}
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "3 false true\ntrue false\n3 3\nneedle rejected\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
