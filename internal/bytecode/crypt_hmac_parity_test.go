package bytecode_test

import "testing"

func TestParityCryptHmacAlgorithms(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import crypt;
import io;
from crypt import hmacBytes;
for (alg in ["sha1", "sha256", "SHA384", "Sha512"]) {
    io.println(alg + " " + crypt.hmac(alg, "Jefe", "what do ya want for nothing?"));
}
let key = bytes.fromHex("0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b");
io.println(crypt.hmacBytes("sha1", key, "Hi There").toHex());
io.println(hmacBytes("sha256", "Jefe", "what do ya want for nothing?").length);
let f = crypt.hmac;
io.println(f("sha1", "Jefe", "what do ya want for nothing?") == crypt.hmac(...["sha1", "Jefe", "what do ya want for nothing?"]));
io.println(crypt.hmac("sha256", "k", "m") == crypt.hmacSha256("k", "m"));
any loose = crypt.hmacBytes;
any one = 1;
for (bad in [func(): any { return crypt.hmac("md5", "k", "m"); }, func(): any { return loose("sha1", "k"); }, func(): any { return crypt.hmac(one, "k", "m"); }, func(): any { return crypt.hmac("sha1", one, "m"); }]) {
    try {
        bad();
    } catch (RuntimeError e) {
        io.println(e.getMessage());
    }
}
`)
	want := `sha1 effcdf6ae5eb2fa2d27416d5f184df9c259a7c79
sha256 5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843
SHA384 af45d2e376484031617f78d2b58a6b1b9c7ef464f5a01b47e42ec3736322445e8e2240ca5e69e2c78b3239ecfab21649
Sha512 164b7a7bfcf819e2e395fbe73b56e0a387bd64222e831fd610270cd7ea2505549758bf75c05a994a6d034f65f8f0e6fdcaeab1a34d4a6b4b636e070a38bce737
b617318655057264e28bc0b6fb378c8ef146be00
32
true
true
crypt.hmac: unsupported algorithm "md5" (use sha1, sha256, sha384 or sha512)
crypt.hmacBytes expects algorithm, secret and message
crypt.hmac algorithm must be a string
crypt.hmac key must be string or bytes
`
	if ev != want || vm != want {
		t.Fatalf("crypt.hmac:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
