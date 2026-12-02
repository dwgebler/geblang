package bytecode_test

import "testing"

func TestParityJwtTimeClaimEdges(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import crypt;
func reason(dict<string, any> claims, dict<string, any> opts): any {
    return crypt.jwtVerifyDetailed(crypt.jwtSign(claims, "k"), "k", opts)["reason"];
}
let maxInt = 9223372036854775807;
let minInt = -9223372036854775807 - 1;
io.println([reason({"exp": maxInt}, {"now": 1000, "leewaySeconds": 10}), reason({"nbf": minInt}, {"now": 1000, "leewaySeconds": 10}), reason({"exp": minInt}, {"now": maxInt, "leewaySeconds": 10})]);
io.println([reason({"nbf": 1000.5}, {"now": 1000}), reason({"exp": 1000.5}, {"now": 1000}), reason({"exp": 1000.5}, {"now": 999})]);
`)
	want := "[null, null, \"expired\"]\n[\"not_yet_valid\", \"expired\", null]\n"
	if ev != want || vm != want {
		t.Fatalf("jwt time claim edges:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
