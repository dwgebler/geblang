package bytecode_test

import "testing"

func TestParityCrypt_RangeErrorsAreValueError(t *testing.T) {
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
let ca = crypt.generateSelfSignedCert({"subject": {"commonName": "ca"}});
let key = crypt.generateEcKey("P-256");
let csr = crypt.generateCsr({"key": key, "subject": {"commonName": "leaf"}});
show(func(): any { return crypt.signCertificate({"csr": csr, "caCert": ca["cert"], "caKey": ca["key"], "serialBits": 31}); });
show(func(): any { return crypt.signCertificate({"csr": csr, "caCert": ca["cert"], "caKey": ca["key"], "serialBits": -1}); });
show(func(): any { return crypt.signCertificate({"csr": csr, "caCert": ca["cert"], "caKey": ca["key"], "serialBits": 32}); });
show(func(): any { return crypt.argon2idHash("pw", {"keyLength": 15}); });
show(func(): any { return crypt.argon2idHash("pw", {"saltLength": 1025}); });
show(func(): any { return crypt.passwordHash("pw", {"algorithm": "argon2i", "keyLength": 1025}); });
show(func(): any { return crypt.passwordHash("pw", {"saltLength": 7}); });
show(func(): any { return crypt.argon2idHash("pw", {"parallelism": 0}); });
show(func(): any { return crypt.generateRsaKey(1023); });
`
	want := `crypt.signCertificate serialBits must be at least 32
crypt.signCertificate serialBits must be at least 32
accepted
crypt: argon2 keyLength must be between 16 and 1024
crypt: argon2 saltLength must be between 8 and 1024
crypt: argon2 keyLength must be between 16 and 1024
crypt: argon2 saltLength must be between 8 and 1024
crypt: argon2 parallelism must be between 1 and 16
crypt.generateRsaKey bits must be between 1024 and 8192
`

	// Act
	eval, vm := parityOutputs(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
