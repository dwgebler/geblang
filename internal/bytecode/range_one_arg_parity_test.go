package bytecode_test

import "testing"

func TestParityRangeOneArgIsRangeFromZero(t *testing.T) {
	source := `import io;
class Counter {
    int n;
    func Counter(int n) { this.n = n; }
    func items(): list<int> { return range(this.n); }
}
func upTo(int n): list<int> { return range(n); }
func attempt(any f): string {
    try {
        f();
        return "ok";
    } catch (Error e) {
        return e.message;
    }
}
io.println(range(3));
io.println(range(0));
io.println(range(-2));
io.println([range(n) == range(0, n) for n in [-3, 0, 1, 7]]);
io.println(upTo(2));
io.println(Counter(1).items());
let f = (int n) => range(n);
io.println(f(3));
io.println([x * 2 for x in range(2)]);
int total = 0;
for (i in range(4)) {
    total += i;
}
io.println(total);
io.println(zrange(3));
io.println(attempt(() => range("3")));
`
	want := "[0, 1, 2, 3]\n[0]\n[0, -1, -2]\n[true, true, true, true]\n[0, 1, 2]\n[0, 1]\n[0, 1, 2, 3]\n[0, 2, 4]\n10\n[0, 1, 2]\nrange end must be int\n"
	ev, vm := parityOutputs(t, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
