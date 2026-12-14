package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const provenResultClasses = `import io;

class Ops {
    static func next(int x): int { return x + 1; }
    static func leak(any v): int { return v; }
    static func pick(int x): int { return x; }
    static func pick(string s): int { return s.length(); }
}

class Box {
    int v;
    func Box(int v) { this.v = v; }
    func get(): int { return this.v; }
    func leak(any v): int { return v; }
}

class SubBox extends Box {
    func SubBox(int v) { parent(v); }
    func get(): string { return "sub"; }
}

class Narrow { func get(): any { return 5; } }
class NarrowSub extends Narrow { func get(): int { return 6; } }

interface Getter { func get(): int; }
class Impl implements Getter { func get(): int { return 7; } }

class Holder<T> {
    any v;
    func Holder(any v) { this.v = v; }
    func get(): T { return this.v; }
}

func show(string label, callable body): void {
    try {
        io.println("${label} ${body()}");
    } catch (Error e) {
        io.println("${label} ${e.class}: ${e.message}");
    }
}
`

func TestParityProvenResultChecks(t *testing.T) {
	source := provenResultClasses + `
func viaParam(Box b): int {
    int t = 0;
    t = b.get();
    return t;
}

func viaInterface(Getter g): int {
    int t = 0;
    t = g.get();
    return t;
}

let b = Box(3);
let s = SubBox(1);
let r = Box(1);
r = SubBox(2);
Box tb = SubBox(4);
let n = NarrowSub();
let nb = Narrow();
let c = Box(1);
let swap = func(): void { c = SubBox(2); };
swap();
int t = 0;
show("static", func(): int { t = t + Ops.next(1); return t; });
show("static leak", func(): int { t = Ops.leak("x"); return t; });
show("static overload", func(): int { t = Ops.pick("abc"); return t; });
show("exact", func(): int { t = b.get(); return t; });
show("exact leak", func(): int { t = b.leak("x"); return t; });
show("reassigned", func(): int { t = r.get(); return t; });
show("exact subclass", func(): int { t = s.get(); return t; });
show("typed base", func(): int { t = tb.get(); return t; });
show("param", func(): int { return viaParam(SubBox(5)); });
show("narrower", func(): int { t = n.get(); return t; });
show("wider", func(): int { t = nb.get(); return t; });
show("interface", func(): int { return viaInterface(Impl()); });
show("closure write", func(): int { t = c.get(); return t; });
show("any receiver", func(): int { any a = SubBox(1); t = a.get(); return t; });
show("generic", func(): int { let h = Holder<int>("x"); t = h.get(); return t; });
func locals(): void {
    let lb = Box(8);
    int u = 0;
    u = lb.get();
    io.println("local exact ${u}");
    let lr = Box(8);
    if (u > 0) {
        lr = SubBox(1);
    }
    try {
        u = lr.get();
    } catch (Error e) {
        io.println("local reassigned ${e.class}: ${e.message}");
    }
}
locals();
`
	want := `static 2
static leak TypeError: Ops.leak expects int return, got string
static overload 3
exact 3
exact leak TypeError: Box.leak expects int return, got string
reassigned TypeError: type error: cannot assign string to int
exact subclass TypeError: type error: cannot assign string to int
typed base TypeError: type error: cannot assign string to int
param TypeError: type error: cannot assign string to int
narrower 6
wider 5
interface 7
closure write TypeError: type error: cannot assign string to int
any receiver TypeError: type error: cannot assign string to int
generic TypeError: Holder.get expects int return, got string
local exact 8
local reassigned TypeError: type error: cannot assign string to int
`
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityProvenCollectionCast(t *testing.T) {
	source := `import io;
any raw = {"id": 1, "name": "x"};
dict<string, any> d = raw as dict<string, any>;
io.println("cast ${d}");
d["k"] = 5;
io.println("cast write ${d}");
dict<string, int> di = {"a": 1} as dict<string, int>;
try {
    any sv = "s";
    di["k"] = sv;
} catch (Error e) {
    io.println("cast tag ${e.class}: ${e.message}");
}
try {
    di = raw as dict<string, int>;
} catch (Error e) {
    io.println("cast fail ${e.class}: ${e.message}");
}
try {
    any five = 5;
    d = five as dict<string, any>;
} catch (Error e) {
    io.println("cast scalar ${e.class}: ${e.message}");
}
func inner(any v): int {
    list<int> xs = v as list<int>;
    try {
        any sv = "s";
        xs.push(sv);
    } catch (Error e) {
        io.println("list tag ${e.class}: ${e.message}");
    }
    return xs.length();
}
io.println(inner([1, 2]));
`
	want := `cast {"id": 1, "name": "x"}
cast write {"id": 1, "name": "x", "k": 5}
cast tag TypeError: cannot assign string to dict<string, int>
cast fail TypeError: cannot cast dict to dict<string, int>: ["name"] is string, not int
cast scalar TypeError: cannot cast int to dict
list tag TypeError: cannot push string to list<int>
2
`
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityProvenResultCrossModule(t *testing.T) {
	dir := t.TempDir()
	donor := `module provendonor;
func passthrough(any next): any { return next; }
export class RBox {
    func get(): int { return 1; }
    func leak(any v): any { return v; }
}
export class RSub extends RBox {
    @passthrough
    func get(): string { return "remote"; }
}
`
	if err := os.WriteFile(filepath.Join(dir, "provendonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import provendonor;
from provendonor import RSub;

class LocalSub extends provendonor.RSub {}

let ls = LocalSub();
let rs = RSub();
let qs = provendonor.RSub();
int t = 0;
try { t = ls.get(); } catch (Error e) { io.println("local subclass ${e.class}: ${e.message}"); }
try { t = rs.get(); } catch (Error e) { io.println("from import ${e.class}: ${e.message}"); }
try { t = qs.get(); } catch (Error e) { io.println("qualified ${e.class}: ${e.message}"); }
io.println(t);
`
	want := `local subclass TypeError: type error: cannot assign string to int
from import TypeError: type error: cannot assign string to int
qualified TypeError: type error: cannot assign string to int
0
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestProvenResultChecksElided(t *testing.T) {
	const classes = `class Ops { static func next(int x): int { return x + 1; } }
class Box { int v; func Box(int v) { this.v = v; } func get(): int { return this.v; } }
class SubBox extends Box { func SubBox(int v) { parent(v); } func get(): string { return "s"; } }
`
	proven := map[string]string{
		"static":           `int t = 0; t = t + Ops.next(1);`,
		"exactGlobal":      `let b = Box(1); int t = 0; t = t + b.get();`,
		"exactLocal":       `func f(): int { let b = Box(1); int t = 0; t = b.get(); return t; }`,
		"exactTypedBase":   `Box b = Box(1); int t = 0; t = b.get();`,
		"collectionCast":   `any raw = {}; dict<string, any> d = raw as dict<string, any>;`,
		"inheritedExact":   `class Leaf extends Box { func Leaf() { parent(1); } } let l = Leaf(); int t = 0; t = l.get();`,
		"constReceiver":    `const b = Box(1); int t = 0; t = b.get();`,
		"staticInFunction": `func f(): int { int t = 0; t = Ops.next(t); return t; }`,
	}
	for name, src := range proven {
		if got := typeAssertCount(t, classes+src); got != 0 {
			t.Errorf("%s: %d OpTypeAssert emitted for a proven result", name, got)
		}
	}
	unproven := map[string]string{
		"reassigned":     `let b = Box(1); b = SubBox(2); int t = 0; t = b.get();`,
		"closureWrite":   `let b = Box(1); let w = func(): void { b = SubBox(2); }; int t = 0; t = b.get();`,
		"subclassExact":  `let s = SubBox(1); int t = 0; t = s.get();`,
		"typedParam":     `func f(Box b): int { int t = 0; t = b.get(); return t; }`,
		"anyReceiver":    `any a = Box(1); int t = 0; t = a.get();`,
		"redeclared":     `func f(): int { let b = Box(1); int t = 0; t = b.get(); if (t > 0) { let b = SubBox(1); } return t; }`,
		"deleted":        `let b = Box(1); int t = 0; t = b.get(); del b; let b = SubBox(1);`,
		"nullable":       `class N { static func f(): ?int { return null; } } int t = 0; t = N.f();`,
		"union":          `class U { static func f(): int|string { return 1; } } int t = 0; t = U.f();`,
		"generic":        `class G<T> { any v; func G(any v) { this.v = v; } func get(): T { return this.v; } } let g = G<int>(1); int t = 0; t = g.get();`,
		"decoratedClass": `func deco(any c): any { return c; } @deco class D { func get(): int { return 1; } } let d = D(); int t = 0; t = d.get();`,
		"methodDeco":     `func deco(any f): any { return f; } class M { @deco func get(): int { return 1; } } let m = M(); int t = 0; t = m.get();`,
		"castMismatch":   `any raw = {}; dict<string, any> d = raw as dict<string, int>;`,
		"castInGeneric":  `func f<T>(any raw): int { dict<string, any> d = raw as dict<string, any>; return 0; }`,
		"crossModule":    `import provendonor; class L extends provendonor.RBox {} let l = L(); int t = 0; t = l.get();`,
		"classBefore":    `func early(): int { int t = 0; t = Late.next(1); return t; } class Late { static func next(int x): int { return x; } }`,
	}
	for name, src := range unproven {
		if got := typeAssertCount(t, classes+src); got == 0 {
			t.Errorf("%s: result check elided without a proof", name)
		}
	}
}
