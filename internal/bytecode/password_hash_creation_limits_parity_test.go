package bytecode_test

import "testing"

func TestParityPasswordHashCreation_RefusesCostsAboveTheVerifyLimits(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
func probe(func(): any f): string {
    try {
        f();
        return "ok";
    } catch (ValueError e) {
        return "ValueError: ${e.message}";
    }
}
io.println(probe(func(): any { return crypt.argon2idHash("pw", {"memory": 262145}); }));
io.println(probe(func(): any { return crypt.argon2idHash("pw", {"time": 17}); }));
io.println(probe(func(): any { return crypt.passwordHash("pw", {"parallelism": 17}); }));
io.println(probe(func(): any { return crypt.passwordHash("pw", {"algorithm": "argon2i", "time": 17}); }));
io.println(probe(func(): any { return crypt.bcryptHash("pw", 17); }));
io.println(probe(func(): any { return crypt.passwordHash("pw", {"algorithm": "bcrypt", "cost": 17}); }));
io.println(probe(func(): any { return crypt.argon2idHash("pw", {"memory": 8192, "time": 16, "parallelism": 16}); }));
`

	// Act
	eval, vm := parityOutputs(t, source)

	// Assert
	want := "ValueError: crypt: argon2 memory must be between 8 and 262144 KiB\n" +
		"ValueError: crypt: argon2 time must be between 1 and 16\n" +
		"ValueError: crypt: argon2 parallelism must be between 1 and 16\n" +
		"ValueError: crypt: argon2 time must be between 1 and 16\n" +
		"ValueError: crypt.bcryptHash: bcrypt cost must be at most 16\n" +
		"ValueError: crypt.passwordHash: bcrypt cost must be at most 16\n" +
		"ok\n"
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
