package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const cloneBoundMethodBody = `
class Holder {
    any cb;
    Counter c;
    func Holder() { this.c = Counter(); this.cb = this.c.inc; }
}

func call(any f): void { f(); }

let h = Holder();
let h2 = clone.deep(h);
call(h2.cb);
io.println("holder ${h.c.v} ${h2.c.v}");

let c = Counter();
let m = c.inc;
let g = {"c": c, "a": m, "b": m, "add": c.add}.deepCopy();
call(g["a"]);
let add = g["add"];
add(5);
add("abc");
io.println("dict ${c.v} ${g["c"].v} ${g["a"] is g["b"]} ${g["a"] is m}");

let lone = clone.deep(c.inc);
lone();
io.println("outside ${c.v}");

let s = Sub();
let sg = [s, s.twice, s.inc].deepCopy();
call(sg[1]);
call(sg[2]);
io.println("sub ${s.v} ${sg[0].v}");

let bx = Box<int>(1);
let bg = clone.deep({"b": bx, "set": bx.set});
let set = bg["set"];
set(5);
io.println("generic ${bx.v} ${bg["b"].v}");
try {
    set("x");
} catch (TypeError e) {
    io.println("generic typed");
}

let st = store.Store();
let c2 = Counter();
st.set("k", {"c": c2, "inc": c2.inc});
let got = st.get("k");
call(got["inc"]);
io.println("store ${c2.v} ${got["c"].v}");

let xs = [1];
let pg = {"xs": xs, "push": xs.push}.deepCopy();
let push = pg["push"];
push(2);
io.println("primitive ${xs} ${pg["xs"]}");
`

const cloneBoundMethodClasses = `
class Counter {
    int v = 0;
    func Counter() {}
    func inc(): void { this.v = this.v + 1; }
    func add(int n): void { this.v = this.v + n; }
    func add(string s): void { this.v = this.v + s.length(); }
}
class Sub extends Counter {
    func Sub() { parent(); }
    func twice(): void { this.inc(); this.inc(); }
}
class Box<T> {
    T v;
    func Box(T v) { this.v = v; }
    func set(T v): void { this.v = v; }
}
`

const cloneBoundMethodWant = "holder 0 1\ndict 0 9 true false\noutside 0\nsub 0 3\ngeneric 1 5\ngeneric typed\nstore 0 1\nprimitive [1] [1, 2]\n"

func TestParityCloneDeepRebindsMethodValues(t *testing.T) {
	source := "import io;\nimport clone;\nimport store;\n" + cloneBoundMethodClasses + cloneBoundMethodBody
	ev, vm := parityOutputsStdlib(t, source)
	if ev != cloneBoundMethodWant || vm != cloneBoundMethodWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, cloneBoundMethodWant)
	}
}

func TestParityCloneDeepRebindsMethodValuesAcrossModules(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "clonebm"), 0o755); err != nil {
		t.Fatal(err)
	}
	module := `module clonebm.counters;

export class Counter {
    int v = 0;
    func Counter() {}
    func inc(): void { this.v = this.v + 1; }
    func add(int n): void { this.v = this.v + n; }
    func add(string s): void { this.v = this.v + s.length(); }
}

export class Box<T> {
    T v;
    func Box(T v) { this.v = v; }
    func set(T v): void { this.v = v; }
}
`
	if err := os.WriteFile(filepath.Join(dir, "clonebm", "counters.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import clone;
import store;
import clonebm.counters as counters;

class Counter extends counters.Counter {
    func Counter() { parent(); }
}
class Sub extends counters.Counter {
    func Sub() { parent(); }
    func twice(): void { this.inc(); this.inc(); }
}
class Box<T> extends counters.Box<T> {
    func Box(T v) { parent(v); }
}
` + cloneBoundMethodBody + `
let mc = counters.Counter();
let mg = clone.deep([mc, mc.inc]);
call(mg[1]);
io.println("module ${mc.v} ${mg[0].v}");
`
	want := cloneBoundMethodWant + "module 0 1\n"
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
