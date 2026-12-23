package bytecode_test

import "testing"

func TestParityBcryptHashCostType_RaisesValueError(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
func attempt(any cost): string {
    try { crypt.bcryptHash("secret", cost); return "hashed"; } catch (Error e) { return "${typeof(e)}: ${e.message}"; }
}
io.println(attempt("12"));
io.println(attempt(1.5f));
io.println(attempt(null));
io.println(attempt(4));
`
	want := "ValueError: crypt.bcryptHash cost must be int, got string\n" +
		"ValueError: crypt.bcryptHash cost must be int, got float\n" +
		"ValueError: crypt.bcryptHash cost must be int, got null\n" +
		"hashed\n"

	// Act
	eval, vm := parityOutputs(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
