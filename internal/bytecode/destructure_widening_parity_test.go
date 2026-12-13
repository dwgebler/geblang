package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const destructureWideningProgram = `import io;
type IF = int|float;
func anyOf(any v): any { return v; }
func attempt(string label, func body): void {
    try {
        body();
        io.println("${label}: ok");
    } catch (TypeError e) {
        io.println("${label}: ${e.message}");
    }
}
float f = 1.0f;
int a = 0;
a, f = 1, 2;
io.println("bare ${a} ${f} ${typeof(f)}");
[a, f] = [3, -4];
io.println("list ${a} ${f} ${typeof(f)}");
bool yes = true;
a, f = 5, yes ? 6 : 7;
io.println("ternary ${f} ${typeof(f)}");
attempt("any source", func(): void { [a, f] = anyOf([1, 2]); });
attempt("any element", func(): void { a, f = 1, anyOf(2); });
io.println("any widened ${f} ${typeof(f)}");
func locals(): void {
    decimal d = 0.5;
    ?float n = null;
    IF u = 1.5f;
    d, n, u = 1, 2, 3;
    io.println("locals ${d} ${typeof(d)} ${n} ${typeof(n)} ${u} ${typeof(u)}");
    let refill = func(): void { [d, n] = [4, 5, 6]; };
    refill();
    io.println("captured ${d} ${typeof(d)} ${n} ${typeof(n)}");
    {n, d} = {"d": 7, "n": -8};
    io.println("dict ${n} ${typeof(n)} ${d} ${typeof(d)}");
    attempt("dict any", func(): void { {d} = anyOf({"d": 9}); });
    io.println("dict any widened ${d} ${typeof(d)}");
}
locals();
class Gauge {
    func set(float start): float {
        decimal step = 0.5;
        [start, step] = [10, 2];
        return start + (step as float);
    }
}
class SubGauge extends Gauge {}
io.println(SubGauge().set(2.5f));
`

func TestDestructuringAssignmentWidensIntegerLiteralsParity(t *testing.T) {
	ev, vm := parityOutputs(t, destructureWideningProgram)
	want := `bare 1 2 float
list 3 -4 float
ternary 6 float
any source: ok
any element: ok
any widened 2 float
locals 1.0 decimal 2 float 3 int
captured 4.0 decimal 5 float
dict -8 float 7.0 decimal
dict any: ok
dict any widened 9.0 decimal
12
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}

func TestDestructuringAssignmentWidensCrossModuleGlobalParity(t *testing.T) {
	dir := t.TempDir()
	module := `module dtwiden;
float ratio = 0.5f;
decimal total = 0.5;
export func reset(): string {
    ratio, total = 2, 3;
    return "${ratio} ${typeof(ratio)} ${total} ${typeof(total)}";
}
`
	if err := os.WriteFile(filepath.Join(dir, "dtwiden.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import dtwiden;
io.println(dtwiden.reset());
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "2 float 3.0 decimal\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}
