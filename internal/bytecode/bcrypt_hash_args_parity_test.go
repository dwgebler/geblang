package bytecode_test

import "testing"

func TestParityBcryptHashArgs_RaiseValueError(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
func attempt(func(): any f): string {
    try { f(); return "hashed"; } catch (Error e) { return "${typeof(e)}: ${e.message}"; }
}
any pw = 5;
list<any> none = [];
list<any> three = ["a", 4, 5];
io.println(attempt(func(): any { return crypt.bcryptHash(pw); }));
io.println(attempt(func(): any { return crypt.bcryptHash(null, 4); }));
io.println(attempt(func(): any { return crypt.bcryptHash("x" as bytes); }));
io.println(attempt(func(): any { return crypt.bcryptHash(...none); }));
io.println(attempt(func(): any { return crypt.bcryptHash(...three); }));
io.println(attempt(func(): any { return crypt.bcryptHash("secret", 4); }));
`
	want := "ValueError: crypt.bcryptHash password must be string, got int\n" +
		"ValueError: crypt.bcryptHash password must be string, got null\n" +
		"ValueError: crypt.bcryptHash password must be string, got bytes\n" +
		"ValueError: crypt.bcryptHash expects password and optional cost\n" +
		"ValueError: crypt.bcryptHash expects password and optional cost\n" +
		"hashed\n"

	// Act
	eval, vm := parityOutputs(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
