package bytecode_test

import "testing"

func TestParityJWTVerifyRefusesSmallOrderEd25519Key(t *testing.T) {
	ev, vm := parityOutputs(t, `import crypt;
import io;
let forged = "eyJhbGciOiJFZERTQSJ9.eyJzdWIiOiJhZG1pbiJ9.AQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA";
let weak = {"kty": "OKP", "crv": "Ed25519", "x": "AQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"};
io.println("${crypt.jwtVerify(forged, weak)} ${crypt.jwtVerifyDetailed(forged, {"keys": [weak]})["reason"]}");
let priv = crypt.generateEd25519Key();
let token = crypt.jwtSign({"sub": "ada"}, priv, {"alg": "EdDSA"});
io.println("${crypt.jwtVerify(token, crypt.jwk(crypt.publicKey(priv)))}");
`)
	want := "null bad_signature\n{\"sub\": \"ada\"}\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
