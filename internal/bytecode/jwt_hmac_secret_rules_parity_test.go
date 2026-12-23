package bytecode_test

import "testing"

func TestParityJWTHmacSecret_RefusesPemOnSignAndEmptyOnVerify(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
import bytes;
import encoding;
let priv = crypt.generateRsaKey(2048);
for (key in [crypt.publicKey(priv), bytes.fromString(priv)]) {
    try {
        crypt.jwtSign({"sub": "x"}, key, {"alg": "HS384"});
        io.println("signed");
    } catch (ValueError e) {
        io.println(e.message);
    }
}
let input = encoding.base64UrlEncode("{\"alg\":\"HS256\",\"typ\":\"JWT\"}") + "." + encoding.base64UrlEncode("{\"sub\":\"x\"}");
let token = input + "." + encoding.base64UrlEncode(crypt.hmacBytes("sha256", "", input));
io.println(crypt.jwtVerify(token, ""));
io.println(crypt.jwtVerify(token, bytes.fromString("")));
io.println(crypt.jwtVerifyDetailed(token, "")["reason"]);
io.println(crypt.jwtVerify(crypt.jwtSign({"sub": "ok"}, "s3cret"), "s3cret"));
`
	want := "crypt.jwtSign: HS384 needs a shared secret, not a PEM key\n" +
		"crypt.jwtSign: HS384 needs a shared secret, not a PEM key\n" +
		"null\nnull\nbad_signature\n{\"sub\": \"ok\"}\n"

	// Act
	eval, vm := parityOutputs(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
