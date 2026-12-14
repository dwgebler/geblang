package bytecode_test

import "testing"

func TestParityForInBinder_AnyTyped_AcceptsEveryElementType(t *testing.T) {
	// Arrange
	source := `import io;

func gen(): generator<int> {
    yield 1;
    yield 2;
}

class Walker {
    func walk(list<float> xs): string {
        string out = "";
        for (any x in xs) {
            out = out + "${x};";
        }
        return out;
    }
}

for (any x in [1, "a", 1.5f, 2.5, true]) {
    io.println(typeof(x));
}
for (?any x in [null, 1]) {
    io.println("${x}");
}
for (any k in {"k": 1}) {
    io.println(k);
}
for (any s in {7}) {
    io.println(s);
}
for (any r in 0..<2) {
    io.println(r);
}
for (any g in gen()) {
    io.println(g);
}
for (int|string u in [3, "b"]) {
    io.println(u);
}
io.println(Walker().walk([0.5f]));
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "int\nstring\nfloat\ndecimal\nbool\nnull\n1\n[\"k\", 1]\n7\n0\n1\n1\n2\n3\nb\n0.5;\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
