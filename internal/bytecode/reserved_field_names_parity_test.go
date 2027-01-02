package bytecode_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"geblang/internal/token"
)

func TestParityReservedWordsAsFieldNames(t *testing.T) {
	// Arrange
	words := slices.Sorted(slices.Values(token.Keywords()))
	var fields, reads strings.Builder
	for _, word := range words {
		fmt.Fprintf(&fields, "string %s = %q;\n", word, word)
		fmt.Fprintf(&reads, "w.%s += \"!\"; io.println(w.%s);\n", word, word)
	}
	source := "import io;\nclass Words {\n" + fields.String() + "}\nlet w = Words();\n" + reads.String()
	want := strings.Join(words, "!\n") + "!\n"

	// Act
	evaluated, compiled := parityOutputs(t, source)

	// Assert
	if evaluated != want || compiled != want {
		t.Fatalf("evaluator:\n%s\nVM:\n%s\nwant:\n%s", evaluated, compiled, want)
	}
}

func TestParityTypeMember_FieldComesBeforeTheType(t *testing.T) {
	// Arrange
	source := `import io;
class Event { string type = "paid"; }
class Sub extends Event {}
class Plain {}
class Failure extends Error { string type; func Failure() { parent("m"); this.type = "card"; } }
func read(any value): any { return value.type; }
io.println("${Event().type} ${read(Sub())} ${read(Plain())} ${Event.type} ${typeof(Sub())} ${read(1)}");
try { throw Failure(); } catch (Error e) { io.println(read(e)); }
`
	want := "paid paid Plain Event Sub int\ncard\n"

	// Act
	evaluated, compiled := parityOutputs(t, source)

	// Assert
	if evaluated != want || compiled != want {
		t.Fatalf("evaluator %q, VM %q, want %q", evaluated, compiled, want)
	}
}
