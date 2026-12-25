package bytecode_test

import "testing"

func TestJSONStringify_IntegersBeyond64Bits_AreNumbersOnBothBackends(t *testing.T) {
	src := `import io;
import json;
import jsonl;
import crypt;
class Row { int n; func Row(int n) { this.n = n; } }
class Named { int n; func Named(int n) { this.n = n; } func __serialize(): any { return {"serialized": this.n}; } }
int big = 9223372036854775808;
int low = -9223372036854775809;
io.println(json.stringify({"n": big, "m": low, "s": 9223372036854775807, "t": "9223372036854775808"}));
io.println(json.stringify([big], {"indent": 1}));
io.println(json.stringify(Row(big)));
io.println(json.stringify(Named(big)));
let sink = io.memory("");
json.write({"n": big}, sink);
io.println(io.toString(sink));
io.println(jsonl.stringify([{"n": big}]).trim());
int wide = "7".repeat(10000) as int;
io.println((json.parse(json.stringify(wide)) as int) == wide);
io.println((json.parseAs(json.stringify(Row(wide)), Row).n) == wide);
string token = crypt.jwtSign({"sub": "a", "id": big}, "0123456789abcdef0123456789abcdef", {"alg": "HS256"});
let claims = crypt.jwtVerify(token, "0123456789abcdef0123456789abcdef");
io.println("${typeof(claims["id"])} ${claims["id"]}");
`
	want := `{"n":9223372036854775808,"m":-9223372036854775809,"s":9223372036854775807,"t":"9223372036854775808"}
[
 9223372036854775808
]
{"n":9223372036854775808}
{"serialized":9223372036854775808}
{"n":9223372036854775808}
{"n":9223372036854775808}
true
true
int 9223372036854775808
`

	ev, vm := parityOutputsStdlib(t, src)

	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
