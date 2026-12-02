package bytecode_test

import "testing"

func TestParityEnumMethodValuesBind(t *testing.T) {
	source := `import io;
interface Shaped {
    func label(): string;
    func describe(string prefix = "a"): string { return prefix + " " + this.label(); }
}
enum Shape implements Shaped {
    Circle, Square;
    func label(): string { return this.variant; }
    func scaled(int size, int factor = 2): int { return size * factor; }
    async func later(int n): int { return n * 10; }
    func count(int n): int {
        for (i in 0..<n) {
            yield i;
        }
    }
}
func apply(callable f, any x): any { return f(x); }
let scaled = Shape.Circle.scaled;
io.println("${scaled} ${typeof(scaled)} ${scaled(3)} ${scaled(factor: 4, size: 3)}");
io.println([1, 2].map(Shape.Square.scaled));
io.println(apply(Shape.Square.describe, "the"));
let describe = Shape.Circle.describe;
io.println(describe(prefix: "one"));
let later = Shape.Circle.later;
io.println(await later(4));
let counted = [];
for (v in Shape.Circle.count(3)) {
    counted.push(v);
}
let count = Shape.Circle.count;
for (v in count(2)) {
    counted.push(v);
}
io.println(counted);
io.println(Shape.Circle.scaled is Shape.Circle.scaled);
try {
    let missing = Shape.Circle.nope;
} catch (RuntimeError e) {
    io.println(e.message);
}
`
	ev, vm := parityOutputs(t, source)
	want := "<func scaled> func 6 12\n[2, 4]\nthe Square\none Circle\n40\n[0, 1, 2, 0, 1]\nfalse\nenum variant Shape.Circle has no field nope\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityImportedEnumMethodValuesBind(t *testing.T) {
	modules := map[string]string{}
	for name, source := range enumDefaultsModules {
		modules[name] = source
	}
	modules["eidmid.gb"] += "export func callValue(callable f): string {\n    return f(8);\n}\n"
	dir := writeParityModules(t, modules)
	source := `import io;
import eidbase;
import eidmid;
enum Local implements eidbase.Sub {
    A;
    func kind(): string { return "L"; }
}
let typed = Local.A.typed;
io.println("${typed} ${typed(1)} ${typed(n: 2, sep: "-")}");
io.println(eidmid.callValue(Local.A.typed));
io.println(eidmid.callValue(eidmid.Remote.R.typed));
let own = eidmid.Remote.R.own;
io.println("${own} ${own(a: 1)}");
let sub = eidmid.Remote.R.sub;
io.println(sub(s: "z"));
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "<func typed> typed:1:L typed-2-L\ntyped:8:L\ntyped:8:R\n<func own> 3\nsub z R\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
