package bytecode_test

import "testing"

func TestParitySysRestrictedIsFalseWithoutAPolicy(t *testing.T) {
	const source = `import async;
import io;
import sys;
from sys import restricted as r;
class Holder { callable f; func Holder(callable f) { this.f = f; } }
let held = sys.restricted;
let holder = Holder(sys.restricted);
let field = holder.f;
io.println("${sys.restricted()} ${r()} ${held()} ${[sys.restricted][0]()} ${field()}");
io.println(await async.run(func(): bool { return sys.restricted(); }));
try { sys.restricted(...[1]); } catch (Error e) { io.println("rejects arguments"); }
`

	evaluated, compiled := parityOutputs(t, source)

	const want = "false false false false false\nfalse\nrejects arguments\n"
	if evaluated != want || compiled != want {
		t.Fatalf("evaluator %q, VM %q, want %q", evaluated, compiled, want)
	}
}
