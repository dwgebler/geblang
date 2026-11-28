package bytecode_test

import "testing"

func TestParityPasswordHashDefaultsAndBcryptLimit(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import crypt;
let hash = crypt.passwordHash("pw");
io.println([hash.startsWith("$argon2id$"), crypt.passwordVerify("pw", hash)]);
try { crypt.bcryptHash("a".repeat(73)); } catch (ValueError e) { io.println(e.message); }
`)
	want := "[true, true]\ncrypt.bcryptHash: bcrypt accepts at most 72 bytes of password (got 73); use argon2id for longer passwords\n"
	if ev != want || vm != want {
		t.Fatalf("password hash default:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
