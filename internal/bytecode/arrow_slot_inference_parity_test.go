package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const arrowSlotProgram = `import io;

class Hooks<T> {
    func(T item): T map = (item) => item;
    list<func(T item): void> watchers = [];
    func pick(): func(T item): T { return this.map; }
    func make(): func(T item): string { return (item) => "${item}!"; }
    func watch(): Hooks<T> {
        this.watchers.push((item) => io.println("saw ${item}"));
        return this;
    }
}

class Named extends Hooks<string> {}

func twice(func(int n): int f = (n) => n * 2): int {
    return f(5);
}

func mk<T>(T seed): func(T x): T {
    return (x) => x;
}

func(string s): string up = (s) => s.upper();
io.println(up("a"));
up = (s) => s + s;
io.println(up("b"));
Hooks<string> h = Hooks<string>();
h.map = (s) => s.upper();
io.println(h.pick()("c"));
h.watchers.push((s) => io.println(s.upper()));
h.watchers.insert(0, (s) => io.println(s.length()));
for (w in h.watchers) { w("dd"); }
io.println(Hooks<int>().make()(4));
Hooks<int>().watch().watchers[0](9);
Named n = Named();
n.map = (s) => s + "?";
io.println(n.pick()("x"));
io.println(twice());
io.println(mk("q")("r"));
list<func(int x): int> fs = [(x) => x + 1, (x) => x * 10];
fs[0] = (x) => x - 1;
io.println(fs.map((f) => f(3)));
dict<string, func(string s): int> d = {"len": (s) => s.length()};
d["up"] = (s) => s.upper().length();
d.set("cnt", (s) => s.count("a"));
io.println(d["cnt"]("banana"));
set<func(int x): bool> preds = {};
preds.add((x) => x > 1);
bool flag = true;
func(int x): int choose = flag ? (x) => x + 100 : (x) => x;
io.println(choose(1));
?func(int x): int maybe = (x) => x * 3;
io.println(maybe(2));
try {
    up(5);
} catch (TypeError e) {
    io.println(e.message);
}
`

const arrowSlotOutput = `A
bb
C
2
DD
4!
saw 9
x?
10
r
[2, 30]
3
101
6
<closure> expects string for parameter 's', got int
`

func TestArrowParametersInferredFromTypedSlotsParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()

	// Act
	evOut, vmOut := parityOutputsModulesDir(t, dir, arrowSlotProgram)

	// Assert
	if evOut != arrowSlotOutput {
		t.Fatalf("evaluator output = %q, want %q", evOut, arrowSlotOutput)
	}
	if vmOut != evOut {
		t.Fatalf("vm output = %q, evaluator output = %q", vmOut, evOut)
	}
}

func TestArrowSlotInferenceStopsAtImportedClassesParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	lib := "module boxmod;\nexport class Box<T> {\n    func(T item): T map = (T item) => item;\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "boxmod.gb"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	source := "import boxmod;\nboxmod.Box<string> b = boxmod.Box<string>();\nb.map = (s) => s.upper();\n"

	// Act
	_, _, evalErr, vmErr := parityModulesDirWithErrors(t, dir, source)

	// Assert
	if vmErr == nil || !strings.Contains(vmErr.Error(), "arrow parameter s needs a type here") {
		t.Fatalf("vm error = %v", vmErr)
	}
	if evalErr == nil || evalErr.Error() != vmErr.Error() {
		t.Fatalf("evaluator error = %v, vm error = %v", evalErr, vmErr)
	}
}
