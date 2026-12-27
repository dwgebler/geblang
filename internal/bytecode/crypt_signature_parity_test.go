package bytecode_test

import "testing"

func TestParityCryptSignature_ResultsAndErrorsAcrossModules(t *testing.T) {
	// Arrange
	modules := map[string]string{"signing.gb": `module signing;
import crypt;
export class Signer {
    string alg;
    string key;
    func Signer(string alg, string key) { this.alg = alg; this.key = key; }
    func sign(any data, dict<string, any> opts = {}): bytes { return crypt.sign(this.alg, this.key, data, opts); }
}
export class SubSigner extends Signer {
    func SubSigner(string alg, string key) { parent(alg, key); }
}
`}
	source := `import io;
import bytes;
import crypt;
import encoding;
import signing;

func show(string label, func(): any f): void {
    try {
        io.println("${label}: ${f()}");
    } catch (ValueError e) {
        io.println("${label}: ValueError: ${e.message}");
    }
}

let rsa = crypt.generateRsaKey(2048);
let keys = {
    "ES256": crypt.generateEcKey("P-256"), "ES384": crypt.generateEcKey("P-384"), "ES512": crypt.generateEcKey("P-521"),
    "RS256": rsa, "RS384": rsa, "RS512": rsa, "PS256": rsa, "PS384": rsa, "PS512": rsa,
    "EdDSA": crypt.generateEd25519Key()
};
for (alg, priv in keys) {
    let sig = signing.SubSigner(alg, priv).sign("hello");
    let jwk = crypt.jwk(priv, {"alg": alg});
    let cert = crypt.generateSelfSignedCert({"subject": {"commonName": "x"}, "key": priv})["cert"];
    io.println("${alg} ${crypt.verify(alg, crypt.publicKey(priv), "hello", sig)} ${crypt.verify(alg, jwk, "hello", sig)} ${crypt.verify(alg, cert, "hello", sig)} ${crypt.verify(alg, jwk, "hellO", sig)} ${crypt.verify(alg, jwk, "hello", bytes.fromHex(""))}");
}
let ec = keys["ES256"];
let pub = crypt.publicKey(ec);
let raw = signing.Signer("ES256", ec).sign("x", {"ecdsaFormat": "raw"});
io.println("raw ${raw.length} ${crypt.verify("ES256", pub, "x", raw, {"ecdsaFormat": "raw"})} ${crypt.verify("ES256", pub, "x", raw)}");
any text = raw.toHex();
show("alg", func(): any { return crypt.verify("HS256", pub, "x", raw); });
show("type", func(): any { return crypt.verify("RS256", pub, "x", raw); });
show("curve", func(): any { return crypt.sign("ES384", ec, "x"); });
show("text signature", func(): any { return crypt.verify("ES256", pub, "x", text); });
show("option", func(): any { return crypt.verify("ES256", pub, "x", raw, {"fmt": "raw"}); });
show("format", func(): any { return crypt.verify("EdDSA", pub, "x", raw, {"ecdsaFormat": "raw"}); });
show("private", func(): any { return crypt.verify("ES256", ec, "x", raw); });
show("jwks", func(): any { return crypt.verify("ES256", crypt.jwks([pub]), "x", raw); });
show("jwk alg", func(): any { return crypt.verify("ES256", {...crypt.jwk(pub), "alg": "ES384"}, "x", raw); });
show("exponent", func(): any { return crypt.verify("RS256", {...crypt.jwk(rsa), "e": encoding.base64UrlEncode(bytes.fromHex("010000000000010001"))}, "x", raw); });
`
	want := ""
	for _, alg := range []string{"ES256", "ES384", "ES512", "RS256", "RS384", "RS512", "PS256", "PS384", "PS512", "EdDSA"} {
		want += alg + " true true true false false\n"
	}
	want += `raw 64 true false
alg: ValueError: crypt.verify alg "HS256" is not supported; use ES256, ES384, ES512, RS256, RS384, RS512, PS256, PS384, PS512 or EdDSA, spelled exactly
type: ValueError: crypt.verify: RS256 needs a key of type RSA, got EC P-256
curve: ValueError: crypt.sign: ES384 needs a key of type EC P-384, got EC P-256
text signature: ValueError: crypt.verify signature must be bytes
option: ValueError: crypt.verify: unknown option "fmt"
format: ValueError: crypt.verify opts.ecdsaFormat applies only to ES256, ES384 and ES512, not EdDSA
private: ValueError: crypt.verify key is a private key; pass the public key, for example crypt.publicKey(privatePem)
jwks: ValueError: crypt.verify key is a JWKS document; pass one JWK from its keys
jwk alg: ValueError: crypt.verify JWK is for alg "ES384", not ES256
exponent: ValueError: crypt.verify RSA exponent must be odd and from 3 to 2147483647
`

	// Act
	eval, vm := parityModuleOutputs(t, modules, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval:\n%s\nvm:\n%s\nwant:\n%s", eval, vm, want)
	}
}
