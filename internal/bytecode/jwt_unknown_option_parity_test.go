package bytecode_test

import "testing"

func TestParityJwtVerify_UnknownOptionKeyRaisesValueError(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
class Verifier {
    dict<any, any> opts;
    func Verifier(dict<any, any> opts) { this.opts = opts; }
    func check(string token): any { return crypt.jwtVerifyDetailed(token, "k", this.opts); }
}
let token = crypt.jwtSign({"iss": "a"}, "k");
let verify = crypt.jwtVerify;
for (opts in [{"audiance": "x"}, {"issuer": "a", "kid": "k1"}, {7: 1}]) {
    try {
        verify(token, "k", opts);
        io.println("accepted");
    } catch (ValueError e) {
        io.println(e.message);
    }
}
try {
    Verifier({"maxAge": 1}).check(token);
} catch (ValueError e) {
    io.println(e.message);
}
try {
    crypt.jwtVerify("junk", "k", {"typo": true});
} catch (ValueError e) {
    io.println(e.message);
}
io.println(crypt.jwtVerify(token, "k", {"allowedAlgs": ["HS256"], "leewaySeconds": 1, "now": 5, "issuer": "a"}) != null);
io.println(Verifier({"audience": "x"}).check(token)["reason"]);
`
	want := `crypt.jwtVerify: unknown option "audiance"
crypt.jwtVerify: unknown option "kid"
crypt.jwtVerify: unknown option 7
crypt.jwtVerifyDetailed: unknown option "maxAge"
crypt.jwtVerify: unknown option "typo"
true
invalid_audience
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
