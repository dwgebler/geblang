package bytecode_test

import "testing"

func TestParityPasswordHashCostNeedsBcrypt(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import crypt;
try {
    crypt.passwordHash("pw", {"cost": 4});
} catch (ValueError e) {
    io.println(e.message);
}
io.println([crypt.passwordHash("pw", {"algorithm": "bcrypt", "cost": 4}).startsWith("$2y$04$"), crypt.passwordHash("pw").startsWith("$argon2id$")]);
`)
	want := "crypt.passwordHash: cost applies to bcrypt; pass \"algorithm\": \"bcrypt\"\n[true, true]\n"
	if ev != want || vm != want {
		t.Fatalf("passwordHash cost:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
