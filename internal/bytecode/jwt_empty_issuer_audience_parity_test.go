package bytecode_test

import "testing"

func TestParityJwtVerify_EmptyIssuerOrAudienceRaisesValueError(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
class Verifier {
    dict<string, any> opts;
    func Verifier(dict<string, any> opts) { this.opts = opts; }
    func check(string token): any { return crypt.jwtVerifyDetailed(token, "k", this.opts); }
}
let token = crypt.jwtSign({"iss": "", "aud": ""}, "k");
let verify = crypt.jwtVerify;
for (opts in [{"issuer": ""}, {"audience": ""}, {"issuer": "a", "audience": ""}]) {
    try {
        verify(token, "k", opts);
        io.println("accepted");
    } catch (ValueError e) {
        io.println(e.message);
    }
}
try {
    Verifier({"audience": ""}).check(token);
} catch (ValueError e) {
    io.println(e.message);
}
try {
    crypt.jwtVerify("junk", "k", {"issuer": ""});
} catch (ValueError e) {
    io.println(e.message);
}
io.println(Verifier({"issuer": " "}).check(token)["reason"]);
`
	want := `crypt.jwtVerify opts.issuer must not be empty
crypt.jwtVerify opts.audience must not be empty
crypt.jwtVerify opts.audience must not be empty
crypt.jwtVerifyDetailed opts.audience must not be empty
crypt.jwtVerify opts.issuer must not be empty
invalid_issuer
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
