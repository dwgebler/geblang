package bytecode_test

import "testing"

func TestParityJwtVerify_HeaderAndKeyRules(t *testing.T) {
	// Arrange
	source := `import io;
import crypt;
import encoding;
import json;

let priv = crypt.generateRsaKey();
let pub = crypt.publicKey(priv);
let ec = crypt.generateEcKey("P-256");
func token(dict<string, any> header, string alg): string {
    let input = encoding.base64UrlEncode(json.stringify(header)) + "." + encoding.base64UrlEncode("{\"sub\":\"a\"}");
    return input + "." + encoding.base64UrlEncode(crypt.sign(alg, priv, input));
}
func reason(string t, any key, dict<string, any> opts = {}): void {
    io.println("${crypt.jwtVerifyDetailed(t, key, opts)["reason"]} ${crypt.jwtVerify(t, key, opts)}");
}
let good = token({"alg": "RS256", "kid": "k"}, "RS256");
let key = crypt.jwk(pub, {"kid": "k"});
reason(token({"alg": "RS256", "crit": ["foo"]}, "RS256"), pub);
reason(token({"alg": "RS256", "crit": null}, "RS256"), key);
reason(crypt.jwtSign({"sub": "a"}, priv, {"alg": "PS384"}), pub);
reason(crypt.jwtSign({"sub": "a"}, priv, {"alg": "PS384"}), key);
reason(good, {...key, "use": "enc"});
reason(good, {"keys": [crypt.jwk(ec, {"kid": "k"}), key]});
reason(good, crypt.publicKey(crypt.generateRsaKey(1024)));
reason(encoding.base64UrlEncode("{\"alg\":\"none\"}") + ".e30.", {...key, "alg": "none"});
for (f in [
    func(): any { return crypt.jwtSign({"sub": "a"}, crypt.generateRsaKey(1024), {"alg": "PS256"}); },
    func(): any { return crypt.jweDecrypt(encoding.base64UrlEncode("{\"alg\":\"dir\",\"enc\":\"A256GCM\",\"crit\":[]}") + "....", "k"); },
    func(): any { return crypt.verifyCertChain({"leaf": crypt.generateSelfSignedCert({"key": ec, "subject": {"commonName": "x"}})["cert"], "allowCritical": ["x"]}); },
]) {
    try { io.println(f()); } catch (Error e) { io.println("${typeof(e)} ${e.message}"); }
}
io.println(crypt.sha384("abc"));
`
	want := `unsupported_critical_header null
unsupported_critical_header null
null {"sub": "a"}
algorithm_not_allowed null
key_not_found null
null {"sub": "a"}
weak_key null
algorithm_not_allowed null
ValueError crypt.jwtSign RSA key must be 2048 to 8192 bits, got 1024
RuntimeError crypt.jweDecrypt: critical headers (crit) are not supported
ValueError crypt.verifyCertChain allowCritical: "x" is not an OID such as "2.5.29.17"
cb00753f45a35e8bb5a03d699ac65007272c32ab0eded1631a8b605a43ff5bed8086072ba1e7cc2358baeca134c825a7
`

	// Act
	eval, vm := parityModuleOutputs(t, map[string]string{}, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval:\n%s\nvm:\n%s\nwant:\n%s", eval, vm, want)
	}
}
