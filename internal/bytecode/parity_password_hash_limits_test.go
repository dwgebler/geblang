package bytecode_test

import "testing"

func TestParityPasswordVerify_RefusesHashCostsOverTheLimits(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
let within = crypt.argon2idHash("pw", {"memory": 8192, "time": 16, "parallelism": 16});
io.println("${crypt.passwordVerify("pw", within)} ${crypt.argon2idVerify("pw", within)}");
for (h in ["$argon2id$v=19$m=4000000,t=1,p=1$c2FsdHNhbHQ$aGFzaGhhc2g", "$argon2id$v=19$m=262145,t=1,p=1$c2FsdHNhbHQ$aGFzaGhhc2g", "$argon2i$v=19$m=8192,t=17,p=1$c2FsdHNhbHQ$aGFzaGhhc2g", "$argon2id$v=19$m=8192,t=1,p=17$c2FsdHNhbHQ$aGFzaGhhc2g"]) {
    io.println("${crypt.passwordVerify("pw", h as string)} ${crypt.argon2idVerify("pw", h as string)}");
}
let b = crypt.bcryptHash("pw", 4);
let b17 = "$2a$17$jvQm8wS6iH4ZwHisB9Odl.D4X9pD2WGnMB5qVq.bGCCrkVnILPYHu";
io.println("${crypt.bcryptVerify("pw", b)} ${crypt.bcryptVerify("pw", b17)} ${crypt.passwordVerify("pw", b17)}");
`

	// Act
	eval, vm := parityOutputs(t, source)

	// Assert
	if want := "true true\nfalse false\nfalse false\nfalse false\nfalse false\ntrue false false\n"; eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
