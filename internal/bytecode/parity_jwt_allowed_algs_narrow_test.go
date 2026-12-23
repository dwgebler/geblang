package bytecode_test

import "testing"

func TestParityJWTAllowedAlgs_OnlyNarrowsTheKeyFamily(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
import bytes;
import encoding;
let priv = crypt.generateRsaKey(2048);
let pub = crypt.publicKey(priv);
let forgedInput = encoding.base64UrlEncode("{\"alg\":\"HS256\",\"typ\":\"JWT\"}") + "." + encoding.base64UrlEncode("{\"sub\":\"mallory\"}");
let forged = forgedInput + "." + encoding.base64UrlEncode(crypt.hmacBytes("sha256", pub, forgedInput));
let rs = crypt.jwtSign({"sub": "alice"}, priv, {"alg": "RS256"});
let hs = crypt.jwtSign({"sub": "bob"}, "secret");
io.println(crypt.jwtVerify(forged, pub, {"allowedAlgs": ["HS256", "RS256"]}) == null);
io.println(crypt.jwtVerify(forged, pub, {"allowedAlgs": ["HS256"]}) == null);
io.println(crypt.jwtVerify(rs, pub, {"allowedAlgs": ["HS256", "RS256"]}) != null);
io.println(crypt.jwtVerify(rs, "secret", {"allowedAlgs": ["HS256", "RS256"]}) == null);
io.println(crypt.jwtVerify(hs, "secret", {"allowedAlgs": ["HS256", "RS256"]}) != null);
let jwk = crypt.jwk(pub);
io.println(crypt.jwtVerify(rs, jwk, {"allowedAlgs": ["HS256", "RS256"]}) != null);
io.println(crypt.jwtVerify(forged, jwk, {"allowedAlgs": ["HS256", "RS256"]}) == null);
for (secret in ["", bytes.fromString("")]) {
    try {
        crypt.jwtSign({"sub": "x"}, secret, {"alg": "HS384"});
        io.println("signed");
    } catch (ValueError e) {
        io.println(e.message);
    }
}
`
	want := "true\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\n" +
		"crypt.jwtSign: HS384 needs a non-empty secret\ncrypt.jwtSign: HS384 needs a non-empty secret\n"

	// Act
	eval, vm := parityOutputs(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
