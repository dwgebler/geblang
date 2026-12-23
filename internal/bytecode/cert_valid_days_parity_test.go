package bytecode_test

import "testing"

func TestParityCertValidDays_OutsideRangeRaisesValueError(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
func show(func(): any f): void {
    try {
        f();
        io.println("accepted");
    } catch (ValueError e) {
        io.println("ValueError " + e.message);
    }
}
let ca = crypt.generateSelfSignedCert({"subject": {"commonName": "ca"}, "validDays": 36500});
let csr = crypt.generateCsr({"key": ca["key"], "subject": {"commonName": "leaf"}});
for (int days in [0, -1, 36501, 106752, 213504, 99999999999]) {
    show(func(): any { return crypt.generateSelfSignedCert({"validDays": days}); });
    show(func(): any { return crypt.signCertificate({"csr": csr, "caCert": ca["cert"], "caKey": ca["key"], "validDays": days}); });
}
show(func(): any { return crypt.generateSelfSignedCert({"validDays": 1}); });
let leaf = crypt.signCertificate({"csr": csr, "caCert": ca["cert"], "caKey": ca["key"], "validDays": 36500});
io.println((crypt.parseCert(leaf)["notAfter"] as string) > "2100");
`
	self := "ValueError crypt.generateSelfSignedCert validDays must be from 1 to 36500\n"
	sign := "ValueError crypt.signCertificate validDays must be from 1 to 36500\n"
	want := ""
	for i := 0; i < 6; i++ {
		want += self + sign
	}
	want += "accepted\ntrue\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
