package bytecode_test

import "testing"

func TestArrowInferenceThroughListMethodResultsParity(t *testing.T) {
	source := `import io;
list<int> xs = [3, 1, 2];
io.println(xs.sorted().map((n) => n * 10));
io.println(xs.filter((n) => n > 1).map((n) => n + 1));
let ys = xs.copy().push(4);
io.println(ys.map((n) => n - 1));
io.println(xs.partition((n) => n > 1).map((part) => part.length()));
io.println(xs.reversed().reduce((acc, n) => acc + n.toString(), ""));
`
	want := "[10, 20, 30]\n[4, 3]\n[2, 0, 1, 3]\n[2, 1]\n213\n"

	vm, eval := parityOutputs(t, source)

	if vm != want || eval != want {
		t.Fatalf("vm=%q eval=%q want=%q", vm, eval, want)
	}
}
