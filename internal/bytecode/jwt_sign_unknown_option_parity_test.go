package bytecode_test

import "testing"

func TestParityJwtSign_UnknownOptionKeyRaisesValueError(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
class Signer {
    dict<any, any> opts;
    func Signer(dict<any, any> opts) { this.opts = opts; }
    func sign(dict<string, any> claims): string { return crypt.jwtSign(claims, "k", this.opts); }
}
let sign = crypt.jwtSign;
for (opts in [{"algo": "RS256"}, {"alg": "HS256", "typ": "JWT"}, {7: 1}]) {
    try {
        sign({"sub": "a"}, "k", opts);
        io.println("accepted");
    } catch (ValueError e) {
        io.println(e.message);
    }
}
try {
    Signer({"kid": "k1", "header": {}}).sign({"sub": "a"});
} catch (ValueError e) {
    io.println(e.message);
}
try {
    crypt.jwtSign({"sub": "a"}, "", {"audience": "x"});
} catch (ValueError e) {
    io.println(e.message);
}
let token = Signer({"alg": "HS384", "allowedAlgs": ["HS384"], "kid": "k1"}).sign({"sub": "a"});
io.println(crypt.jwtDecode(token)["header"]);
io.println(crypt.jwtVerify(crypt.jwtSign({"sub": "a"}, "k", {}), "k")["sub"]);
`
	want := `crypt.jwtSign: unknown option "algo"
crypt.jwtSign: unknown option "typ"
crypt.jwtSign: unknown option 7
crypt.jwtSign: unknown option "header"
crypt.jwtSign: unknown option "audience"
{"alg": "HS384", "kid": "k1", "typ": "JWT"}
a
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
