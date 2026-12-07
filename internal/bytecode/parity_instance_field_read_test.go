package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityFieldReadsByReceiverKind(t *testing.T) {
	source := `import io;
import math;

enum Color { Red, Green, Blue }
enum Shape { Circle(int), Square(int, int) }
enum Level: int { Low = 1, High = 9 }

class Plain {
    int x = 1;
    string label = "p";
    static int count = 4;
    func Plain() {}
    func twice(): int { return this.x * 2; }
}

class Magic {
    int real = 5;
    func Magic() {}
    func __get(string name): any { return "magic:" + name; }
}

class StaticMagic {
    static func __getStatic(string name): any { return "static:" + name; }
}

class Child extends Plain {
    int y = 3;
    func Child() { parent(); }
}

class Failure extends Error {
    int code = 7;
}

func show(string label, callable body): void {
    try {
        io.println("${label} ${body()}");
    } catch (Error e) {
        io.println("${label} ${e.class}: ${e.message}");
    }
}

let p = Plain();
let m = Magic();
let c = Child();
show("field", func(): any { return p.x; });
show("method value", func(): any { let f = p.twice; return f(); });
show("static", func(): any { return Plain.count; });
show("static magic", func(): any { return StaticMagic.anything; });
show("magic present", func(): any { return m.real; });
show("magic missing", func(): any { return m.other; });
show("inherited field", func(): any { return c.x + c.y; });
show("missing", func(): any { any a = p; return a.nope; });
show("enum variant", func(): any { return Color.Green; });
show("enum missing", func(): any { any e = Color; return e.Purple; });
show("variant name", func(): any { return Color.Blue.variant; });
show("variant fields", func(): any { return Shape.Square(2, 3).fields; });
show("backed value", func(): any { return Level.High.value; });
show("module", func(): any { let f = math.sqrt; return f(16); });
show("dict length", func(): any { any d = {"a": 1}; return d.length; });
show("dict key", func(): any { any d = {"a": 1}; return d.a; });
show("string length", func(): any { any s = "abc"; return s.length; });
show("error field", func(): any { try { throw Failure("bad"); } catch (Failure f) { return "${f.code} ${f.message}"; } return ""; });
show("null", func(): any { any n = null; return n.x; });
for (int i = 0; i < 3; i++) {
    any r = i == 1 ? m : p;
    show("mixed ${i}", func(): any { return r.real; });
}
`
	want := `field 1
method value 2
static 4
static magic static:anything
magic present 5
magic missing magic:other
inherited field 4
missing RuntimeError: Plain has no field nope
enum variant Color.Green
enum missing RuntimeError: enum Color has no variant Purple
variant name Blue
variant fields [2, 3]
backed value 9
module 4
dict length 1
dict key RuntimeError: dict has no field a
string length 3
error field 7 bad
null RuntimeError: null has no field x
mixed 0 RuntimeError: Plain has no field real
mixed 1 5
mixed 2 RuntimeError: Plain has no field real
`
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityFieldReadsAcrossModules(t *testing.T) {
	dir := t.TempDir()
	donor := `module fieldreaddonor;
export let counter = 3;
export func bump(): void { counter = counter + 1; }
export class Remote {
    int v = 11;
    static int shared = 2;
    func Remote() {}
    func __get(string name): any { return "remote:" + name; }
}
export enum Mode { On, Off }
`
	if err := os.WriteFile(filepath.Join(dir, "fieldreaddonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import fieldreaddonor as d;

class Local extends d.Remote {
    int w = 4;
    func Local() { parent(); }
}

let r = d.Remote();
let l = Local();
io.println(d.counter);
io.println(d.Remote.shared);
io.println(d.Mode.Off);
io.println(r.v);
io.println(r.missing);
io.println(l.v + l.w);
io.println(l.other);
for (int i = 0; i < 2; i++) {
    d.bump();
    io.println(d.counter);
}
`
	want := "3\n2\nMode.Off\n11\nremote:missing\n15\nremote:other\n4\n5\n"
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
