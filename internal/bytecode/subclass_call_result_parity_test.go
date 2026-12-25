package bytecode_test

import "testing"

func TestParitySubclassMethodOnADeclaredParentResult(t *testing.T) {
	// Arrange
	src := `import io;
class P { func name(): string { return "p"; } }
class S extends P { func own(): int { return 7; } }
func mk(): P { return S(); }
func either(bool plain): P { if (plain) { return P(); } return S(); }
let held = mk();
io.println(mk().own());
io.println(held.own());
io.println(either(false).own());
io.println(either(true).name().upper());
`

	// Act
	ev, vm := parityOutputs(t, src)

	// Assert
	if want := "7\n7\n7\nP\n"; ev != want || vm != want {
		t.Fatalf("evaluator %q, VM %q, want %q", ev, vm, want)
	}
}
