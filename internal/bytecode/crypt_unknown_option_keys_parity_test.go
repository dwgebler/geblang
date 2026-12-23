package bytecode_test

import "testing"

func TestParityCrypt_RejectUnknownOptionKeys(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
func show(func(): any f): void {
    try {
        f();
        io.println("accepted");
    } catch (ValueError e) {
        io.println(e.message);
    }
}
show(func(): any { return crypt.passwordHash("pw", {"algorithm": "argon2id", "cost": 4}); });
show(func(): any { return crypt.passwordHash("pw", {"algorithm": "bcrypt", "time": 1}); });
show(func(): any { return crypt.passwordHash("pw", {"algorithm": "bcrypt", "cost": 4}); });
show(func(): any { return crypt.argon2idHash("pw", {"mem": 1}); });
show(func(): any { return crypt.argon2idHash("pw", {"memory": 8192, "time": 1, "parallelism": 1, "keyLength": 16, "saltLength": 8}); });
show(func(): any { return crypt.generateSelfSignedCert({"subject": {"commonName": "x"}, "validFor": 3}); });
show(func(): any { return crypt.generateSelfSignedCert({"subject": {"o": "x"}}); });
let key = crypt.generateEcKey("P-256");
show(func(): any { return crypt.generateCsr({"key": key, "names": ["a"]}); });
let ca = crypt.generateSelfSignedCert({"subject": {"commonName": "ca"}});
let csr = crypt.generateCsr({"key": key, "subject": {"commonName": "leaf"}});
show(func(): any { return crypt.signCertificate({"csr": csr, "caCert": ca["cert"], "caKey": ca["key"], "serial": 64}); });
show(func(): any { return crypt.signCertificate({"csr": csr, "caCert": ca["cert"], "caKey": ca["key"], "serialBits": 64, "isCA": false}); });
`
	want := `crypt.passwordHash: unknown option "cost"
crypt.passwordHash: unknown option "time"
accepted
crypt.argon2idHash: unknown option "mem"
accepted
crypt.generateSelfSignedCert: unknown option "validFor"
crypt.generateSelfSignedCert subject: unknown option "o"
crypt.generateCsr: unknown option "names"
crypt.signCertificate: unknown option "serial"
accepted
`

	// Act
	eval, vm := parityOutputs(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
