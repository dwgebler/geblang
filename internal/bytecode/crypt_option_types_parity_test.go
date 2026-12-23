package bytecode_test

import "testing"

func TestParityCryptOptions_WrongTypesRaiseValueError(t *testing.T) {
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
show(func(): any { return crypt.passwordHash("pw", {"algorithm": 1}); });
show(func(): any { return crypt.passwordHash("pw", {"algorithm": "bcrypt", "cost": "12"}); });
show(func(): any { return crypt.passwordHash("pw", {"memory": "65536"}); });
show(func(): any { return crypt.argon2idHash("pw", {"time": true}); });
show(func(): any { return crypt.argon2idHash("pw", {"saltLength": 1.5}); });
let ca = crypt.generateSelfSignedCert({"subject": {"commonName": "ca"}});
let leafKey = crypt.generateEcKey("P-256");
let csr = crypt.generateCsr({"key": leafKey, "subject": {"commonName": "leaf"}});
show(func(): any { return crypt.signCertificate({"csr": csr, "caCert": ca["cert"], "caKey": ca["key"], "isCA": "true"}); });
show(func(): any { return crypt.signCertificate({"csr": csr, "caCert": ca["cert"], "caKey": ca["key"], "notBefore": 1}); });
show(func(): any { return crypt.signCertificate({"csr": csr, "caCert": ca["cert"], "caKey": ca["key"], "validDays": "90"}); });
show(func(): any { return crypt.signCertificate({"csr": csr, "caCert": ca["cert"], "caKey": ca["key"], "serialBits": "64"}); });
show(func(): any { return crypt.signCertificate({"csr": 5, "caCert": ca["cert"], "caKey": ca["key"]}); });
show(func(): any { return crypt.signCertificate({"csr": csr, "caCert": ca["cert"], "caKey": ca["key"], "dnsNames": "a.example"}); });
show(func(): any { return crypt.signCertificate({"csr": csr, "caCert": ca["cert"], "caKey": ca["key"], "ipAddresses": ["10.0.0.300"]}); });
show(func(): any { return crypt.generateSelfSignedCert({"subject": "ca"}); });
show(func(): any { return crypt.generateSelfSignedCert({"subject": {"commonName": 1}}); });
show(func(): any { return crypt.generateSelfSignedCert({"keyType": 256}); });
show(func(): any { return crypt.generateSelfSignedCert({"key": 1}); });
show(func(): any { return crypt.generateSelfSignedCert({"dnsNames": ["a.example", 2]}); });
show(func(): any { return crypt.generateCsr({"key": leafKey, "ipAddresses": "10.0.0.1"}); });
let leaf = crypt.signCertificate({"csr": csr, "caCert": ca["cert"], "caKey": ca["key"], "isCA": true, "notBefore": "2026-01-01T00:00:00Z", "validDays": 30, "serialBits": 64, "dnsNames": ["a.example"], "ipAddresses": ["10.0.0.1"]});
let info = crypt.parseCert(leaf);
io.println("${info["isCA"]} ${info["notBefore"]} ${info["dnsNames"]}");
io.println(crypt.passwordVerify("pw", crypt.passwordHash("pw", {"algorithm": "bcrypt", "cost": 4})));
`
	want := `crypt.passwordHash algorithm must be a string
crypt.passwordHash cost must be an int
crypt: argon2 memory must be an int
crypt: argon2 time must be an int
crypt: argon2 saltLength must be an int
crypt.signCertificate isCA must be a bool
crypt.signCertificate notBefore must be a string
crypt.signCertificate validDays must be an int
crypt.signCertificate serialBits must be an int
crypt.signCertificate csr must be a string
crypt.signCertificate dnsNames must be a list of strings
crypt.signCertificate ipAddresses entry "10.0.0.300" is not an IP address
crypt.generateSelfSignedCert subject must be a dict
crypt.generateSelfSignedCert subject commonName must be a string
crypt.generateSelfSignedCert keyType must be a string
crypt.generateSelfSignedCert key must be a string
crypt.generateSelfSignedCert dnsNames must be a list of strings
crypt.generateCsr ipAddresses must be a list of strings
true 2026-01-01T00:00:00Z ["a.example"]
true
`

	// Act
	eval, vm := parityOutputs(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
