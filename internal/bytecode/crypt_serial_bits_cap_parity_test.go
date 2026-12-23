package bytecode_test

import "testing"

func TestParityCrypt_SerialBitsAbove159AreValueError(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
let ca = crypt.generateSelfSignedCert({"subject": {"commonName": "ca"}});
let key = crypt.generateEcKey("P-256");
let csr = crypt.generateCsr({"key": key, "subject": {"commonName": "leaf"}});
let sign = crypt.signCertificate;
for (bits in [160, 4096, 159]) {
    for (f in [
        func(): string { return crypt.signCertificate({"csr": csr, "caCert": ca["cert"], "caKey": ca["key"], "serialBits": bits}); },
        func(): string { return sign({"csr": csr, "caCert": ca["cert"], "caKey": ca["key"], "serialBits": bits}); }
    ]) {
        try {
            let cert = f();
            io.println(crypt.parseCert(cert)["serialNumber"].length() <= 40);
        } catch (ValueError e) {
            io.println(e.message);
        }
    }
}
`
	want := `crypt.signCertificate serialBits must be at most 159
crypt.signCertificate serialBits must be at most 159
crypt.signCertificate serialBits must be at most 159
crypt.signCertificate serialBits must be at most 159
true
true
`

	// Act
	eval, vm := parityOutputs(t, source)

	// Assert
	if eval != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", eval, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
