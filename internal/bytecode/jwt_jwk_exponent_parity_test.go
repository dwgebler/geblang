package bytecode_test

import "testing"

func TestParityJwtVerify_JWKExponentIsReadInFull(t *testing.T) {
	// Arrange
	source := `import io;
import bytes;
import crypt;
import encoding;

let priv = crypt.generateRsaKey(2048);
let token = crypt.jwtSign({"sub": "a"}, priv, {"alg": "RS256", "kid": "k"});
for (exponent in ["010001", "00010001", "010000000000010001", "0100010001", "80000001", "010000", "01", "00"]) {
    dict<string, any> jwk = {...crypt.jwk(priv, {"kid": "k"}), "e": encoding.base64UrlEncode(bytes.fromHex(exponent))};
    let single = crypt.jwtVerifyDetailed(token, jwk);
    let fromSet = crypt.jwtVerifyDetailed(token, {"keys": [jwk]});
    io.println("${exponent} ${single["valid"]} ${single["reason"]} ${fromSet["reason"]} ${crypt.jwtVerify(token, jwk) == null}");
}
let small = crypt.generateRsaKey(1024);
io.println(crypt.jwtVerify(crypt.jwtSign({"sub": "small"}, small, {"alg": "RS256"}), crypt.jwk(small)) != null);
`
	want := `010001 true null null false
00010001 true null null false
010000000000010001 false key_not_found key_not_found true
0100010001 false key_not_found key_not_found true
80000001 false key_not_found key_not_found true
010000 false key_not_found key_not_found true
01 false key_not_found key_not_found true
00 false key_not_found key_not_found true
true
`

	// Act
	eval, vm := parityModuleOutputs(t, map[string]string{}, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval:\n%s\nvm:\n%s\nwant:\n%s", eval, vm, want)
	}
}
