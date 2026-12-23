package bytecode_test

import "testing"

func TestParityJwtVerify_IssuerAndAudienceOptions(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
func ok(any claims, dict<string, any> opts): bool {
    return crypt.jwtVerify(crypt.jwtSign(claims, "k"), "k", opts) != null;
}
func reason(any claims, dict<string, any> opts): any {
    return crypt.jwtVerifyDetailed(crypt.jwtSign(claims, "k"), "k", opts)["reason"];
}
class Verifier {
    dict<string, any> opts;
    func Verifier(dict<string, any> opts) { this.opts = opts; }
    func check(string token, any key): any { return crypt.jwtVerify(token, key, this.opts); }
}
io.println([ok({"iss": "a"}, {"issuer": "a"}), ok({"iss": "b"}, {"issuer": "a"}), ok({}, {"issuer": "a"}), ok({"iss": 1}, {"issuer": "a"})]);
io.println([ok({"aud": "x"}, {"audience": "x"}), ok({"aud": ["y", "x"]}, {"audience": "x"}), ok({"aud": ["y"]}, {"audience": "x"}), ok({}, {"audience": "x"}), ok({"aud": 1}, {"audience": "x"}), ok({"aud": ["x", 1]}, {"audience": "x"}), ok({"aud": {"x": 1}}, {"audience": "x"})]);
io.println([ok(["a"], {}), ok(["a"], {"issuer": "a"}), ok("s", {"audience": "x"}), ok({"iss": "a", "aud": "x"}, {"issuer": "a", "audience": "x"}), ok({"iss": "a", "aud": "y"}, {"issuer": "a", "audience": "x"})]);
io.println([reason({"iss": "b"}, {"issuer": "a"}), reason({"iss": "a"}, {"issuer": "a", "audience": "x"}), reason({"iss": "a", "aud": "x"}, {"issuer": "a", "audience": "x"}), reason({"exp": 1, "iss": "b"}, {"issuer": "a"})]);
let priv = crypt.generateEcKey("P-256");
let set = crypt.jwks([{"pem": crypt.publicKey(priv), "kid": "k1"}]);
let token = crypt.jwtSign({"iss": "a", "aud": ["x"]}, priv, {"alg": "ES256", "kid": "k1"});
let good = Verifier({"issuer": "a", "audience": "x"});
let bad = Verifier({"audience": "z"});
io.println([good.check(token, set) != null, bad.check(token, set) != null, good.check(token, crypt.publicKey(priv)) != null]);
let verify = crypt.jwtVerify;
io.println([verify(token, set, {"issuer": "a"}) != null, verify(token, set, {"issuer": "b"}) == null]);
for (opts in [{"issuer": 1}, {"audience": ["x"]}]) {
    try {
        crypt.jwtVerify(token, set, opts);
        io.println("accepted");
    } catch (Error e) {
        io.println(e.message);
    }
}
`
	want := `[true, false, false, false]
[true, true, false, false, false, false, false]
[true, false, false, true, false]
["invalid_issuer", "invalid_audience", null, "expired"]
[true, false, true]
[true, true]
crypt.jwtVerify opts.issuer must be a string
crypt.jwtVerify opts.audience must be a string
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
