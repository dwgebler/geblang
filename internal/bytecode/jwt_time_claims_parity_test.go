package bytecode_test

import "testing"

func TestParityJwtTimeClaims(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import crypt;
func ok(dict<string, any> claims, dict<string, any> opts): bool {
    return crypt.jwtVerify(crypt.jwtSign(claims, "k"), "k", opts) != null;
}
io.println([ok({"exp": 1001}, {"now": 1000}), ok({"exp": 1000}, {"now": 1000}), ok({"nbf": 1001}, {"now": 1000}), ok({"exp": 995}, {"now": 1000, "leewaySeconds": 10}), ok({"exp": "x"}, {"now": 1})]);
let token = crypt.jwtSign({"exp": 1000}, "k");
io.println([crypt.jwtVerifyDetailed(token, "k", {"now": 999})["valid"], crypt.jwtVerifyDetailed(token, "k", {"now": 1000})["reason"], crypt.jwtVerifyDetailed(token, "x")["reason"], crypt.jwtVerifyDetailed("a.b", "k")["reason"]]);
`)
	want := "[true, false, false, true, false]\n[true, \"expired\", \"bad_signature\", \"malformed\"]\n"
	if ev != want || vm != want {
		t.Fatalf("jwt time claims:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
