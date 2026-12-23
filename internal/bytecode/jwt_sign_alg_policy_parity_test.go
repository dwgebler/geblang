package bytecode_test

import "testing"

func TestParityJwtSignAlgPolicy_RaisesValueError(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
func attempt(dict<string, any> opts): string {
    try { crypt.jwtSign({"u": "x"}, "shh", opts); return "signed"; } catch (Error e) { return "${typeof(e)}: ${e.message}"; }
}
io.println(attempt({"alg": "none"}));
io.println(attempt({"alg": "HS384", "allowedAlgs": ["HS256"]}));
io.println(attempt({"alg": "none", "allowedAlgs": ["none"]}));
`
	want := "ValueError: crypt.jwtSign: alg \"none\" rejected by default; pass opts.allowedAlgs containing \"none\" to opt in\n" +
		"ValueError: crypt.jwtSign: alg \"HS384\" not in opts.allowedAlgs\n" +
		"signed\n"

	// Act
	eval, vm := parityOutputs(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
