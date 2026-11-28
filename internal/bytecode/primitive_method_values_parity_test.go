package bytecode_test

import "testing"

func TestParityPrimitiveMethodValues(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
list<int> xs = [1, 2, 3];
let find = xs.indexOf;
xs.push(7);
let replace = "aaa".replace;
io.println([find(7), ("abc".upper)(), replace(from: "a", to: "b", count: 1), [[1], [2]].map([5].indexOf), xs.length]);
try { replace(nope: "x"); } catch (Error e) { io.println(e.message); }
`)
	want := "[3, \"ABC\", \"baa\", [-1, -1], 4]\nstring.replace has no parameter nope\n"
	if ev != want || vm != want {
		t.Fatalf("primitive method values:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
