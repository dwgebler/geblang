package bytecode_test

import "testing"

func TestParityJWTVerifyPinsBytesPEMKeysToTheirFamily(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
import bytes;
import encoding;

dict<string, list<string>> keys = {
    "RS256": [crypt.generateRsaKey(2048)],
    "ES256": [crypt.generateEcKey("P-256")],
    "EdDSA": [crypt.generateEd25519Key()]
};
for (alg in ["RS256", "ES256", "EdDSA"]) {
    string priv = keys[alg][0];
    bytes pub = bytes.fromString(crypt.publicKey(priv));
    string forgedInput = encoding.base64UrlEncode("{\"alg\":\"HS256\",\"typ\":\"JWT\"}") + "." + encoding.base64UrlEncode("{\"sub\":\"admin\"}");
    string forged = forgedInput + "." + encoding.base64UrlEncode(crypt.hmacBytes("sha256", pub, forgedInput));
    string real = crypt.jwtSign({"sub": "user"}, bytes.fromString(priv), {"alg": alg});
    io.println("${alg} forged: ${crypt.jwtVerify(forged, pub)}");
    io.println("${alg} real: ${crypt.jwtVerify(real, pub)}");
}
bytes secret = bytes.fromString("shared-secret");
io.println("hmac: ${crypt.jwtVerify(crypt.jwtSign({"sub": "s"}, secret), secret)}");
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "RS256 forged: null\nRS256 real: {\"sub\": \"user\"}\n" +
		"ES256 forged: null\nES256 real: {\"sub\": \"user\"}\n" +
		"EdDSA forged: null\nEdDSA real: {\"sub\": \"user\"}\n" +
		"hmac: {\"sub\": \"s\"}\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
