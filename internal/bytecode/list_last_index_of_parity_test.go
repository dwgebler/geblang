package bytecode_test

import "testing"

func TestParityListLastIndexOf(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
class V {
    int n;
    func V(int n) { this.n = n; }
    func __eq(any other): bool { return other instanceof V && (other as V).n == this.n; }
}
any untyped = ["a", "b", "a"];
io.println([[1, 2, 3, 2].lastIndexOf(2), [1].lastIndexOf(5), [].lastIndexOf(1), [1, 1.0].lastIndexOf(1), [V(1), V(1)].lastIndexOf(V(1)), untyped.lastIndexOf("a"), "abcb".lastIndexOf("b")]);
`)
	want := "[3, -1, -1, 1, 1, 2, 3]\n"
	if ev != want || vm != want {
		t.Fatalf("list.lastIndexOf:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
