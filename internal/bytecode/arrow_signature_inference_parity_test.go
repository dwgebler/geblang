package bytecode_test

import (
	"strings"
	"testing"
)

func TestArrowParametersInferredFromSignatureTypesParity(t *testing.T) {
	source := `import io;

func apply(int a, func(int): int f): int { return f(a); }
func join(string s, func(string, int): string f): string { return f(s, 2); }
func mapAll<T>(list<T> xs, func(T): T f): list<T> {
    list<T> out = [];
    for (T x in xs) { out.push(f(x)); }
    return out;
}
func run(func(int): int f): int { return f(1); }
func run(string s, func(int): int f): int { return f(s.length()); }

interface Mapper { func over(func(string): string f): string; }
class Up implements Mapper { func over(func(string): string f): string { return f("x"); } }

class Box {
    int v;
    func Box(int v, func(int): int setup) { this.v = setup(v); }
    func map(func(int): int f): Box { return Box(f(this.v), (n) => n); }
    static func make(func(): int f): Box { return Box(f(), (n) => n * 10); }
    static func read(string s, func(string): int f): Box { return Box(f(s), (n) => n); }
}
class SubBox extends Box {
    func SubBox(int v) { parent(v, (n) => n + 1); }
}

io.println(apply(3, (n) => n * 2));
io.println(apply(f: (n) => n + 5, a: 1));
io.println(join("ab", (s, k) => s.repeat(k)));
io.println(mapAll([1, 2], (x) => x + 1));
io.println(mapAll(["a"], (x) => x.upper()));
io.println(run((n) => n + 1));
io.println(run("abc", (n) => n * 2));
Mapper m = Up();
io.println(m.over((s) => s.upper()));
func(func(int): int): int runner = run;
io.println(runner((n) => n + 40));
Box b = Box(4, (n) => n - 1);
io.println(b.v);
io.println(b.map((n) => n * 3).v);
io.println(Box.make(() => 7).v);
io.println(SubBox(5).map((n) => n + 100).v);
io.println(Box.read("abc", (s) => s.length()).v);
io.println(SubBox.read("ab", (s) => s.length()).v);
`
	want := "6\n6\nabab\n[2, 3]\n[\"A\"]\n2\n6\nX\n41\n3\n9\n70\n106\n3\n2\n"

	vm, eval := parityOutputs(t, source)

	if vm != want || eval != want {
		t.Fatalf("vm=%q eval=%q want=%q", vm, eval, want)
	}
}

func TestArrowParameterLeftUntypedWhenSignatureHintsDisagreeParity(t *testing.T) {
	cases := map[string]string{
		"overloads disagree": `func q(func(int): int f): int { return 1; }
func q(func(string): int f): int { return 2; }
q((n) => 1);
`,
		"unbound type parameter": `func g<T>(func(T): T f): int { return 1; }
g((n) => n);
`,
		"plain func declaration": `func f = (n) => n * n;
`,
		"untyped let reassignment": `func(int): int sq = (int n) => n * n;
let g = sq;
g = (n) => n;
`,
		"raw generic receiver": `class Hooks<T> { func(T item): T map = (T item) => item; }
Hooks h = Hooks();
h.map = (n) => n;
`,
	}
	for label, source := range cases {
		_, _, evalErr, vmErr := parityModulesDirWithErrors(t, t.TempDir(), source)
		if vmErr == nil || evalErr == nil || !strings.Contains(vmErr.Error(), "arrow parameter n needs a type here") || vmErr.Error() != evalErr.Error() {
			t.Fatalf("%s: vm=%v eval=%v", label, vmErr, evalErr)
		}
	}
}

func TestArrowParametersInferredFromGenericReceiversParity(t *testing.T) {
	// Arrange
	source := `import io;

interface Each<T> {
    func each(func(T item): void action): void;
}

class Stack<T> implements Each<T> {
    list<T> items = [];
    list<func(T item): void> watchers = [];
    func push(T item): Stack<T> { this.items.push(item); return this; }
    func each(func(T item): void action): void {
        for (T item in this.items) { action(item); }
    }
    func fold<A>(A seed, func(A acc, T item): A step): A {
        A acc = seed;
        for (T item in this.items) { acc = step(acc, item); }
        return acc;
    }
}

func walk(Each<string> e): void {
    e.each((x) => io.println(x.upper()));
}

let s = Stack<string>().push("a").push("bb");
walk(s);
s.each((x) => io.println(x + x));
io.println(s.fold(0, (acc, x) => acc + x.length()));
let more = s.push("c");
io.println(more.fold("", (acc, x) => acc + x));
s.watchers.push((string x) => io.println(x));
io.println(s.watchers.filter((w) => w != null).length());
`

	// Act
	evOut, vmOut := parityOutputs(t, source)

	// Assert
	want := "A\nBB\naa\nbbbb\n3\nabbc\n1\n"
	if evOut != want {
		t.Fatalf("evaluator output = %q, want %q", evOut, want)
	}
	if vmOut != evOut {
		t.Fatalf("vm output = %q, evaluator output = %q", vmOut, evOut)
	}
}
