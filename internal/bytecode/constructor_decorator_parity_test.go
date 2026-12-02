package bytecode_test

import (
	"strings"
	"testing"
)

const ctorDecoratorPrelude = `import io;
func tag(any f): any {
    io.println("tag applied");
    return func(any ...a): any {
        io.println("pre ${a}");
        any r = f(...a);
        io.println("post ${r}");
        return "ignored";
    };
}
`

func TestParityConstructorDecoratorWrapsConstruction(t *testing.T) {
	source := ctorDecoratorPrelude + `class K {
    int v;
    @tag
    func K(int v) { io.println("body"); this.v = v; }
}
any k = K(3);
io.println("${k.v} ${typeof(k)}");
any cls = K;
io.println(cls(4).v);
`
	ev, vm := parityOutputs(t, source)
	want := "tag applied\npre [3]\nbody\npost null\n3 K\npre [4]\nbody\npost null\n4\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityConstructorDecoratorParentOrder(t *testing.T) {
	source := ctorDecoratorPrelude + `class G {
    func G() { io.println("G()"); }
}
class P extends G {
    int p = 0;
    @tag
    func P() { io.println("P()"); this.p = 1; }
    @tag
    func P(int p) { parent(); io.println("P(int)"); this.p = p; }
}
class Q extends G {
    int q = 0;
    @tag
    func Q() { io.println("Q()"); this.q = 1; }
}
class Child extends Q {
    func Child(int c) { io.println("Child body"); }
}
class Inherits extends Q {}
any a = P();
io.println(a.p);
any b = P(5);
io.println(b.p);
any c = Child(1);
io.println(c.q);
any d = Inherits();
io.println(d.q);
`
	ev, vm := parityOutputs(t, source)
	want := "tag applied\ntag applied\ntag applied\n" +
		"G()\npre []\nP()\npost null\n1\n" +
		"pre [5]\nG()\nP(int)\npost null\n5\n" +
		"G()\npre []\nQ()\npost null\nChild body\n1\n" +
		"G()\npre []\nQ()\npost null\n1\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityConstructorDecoratorArgumentsAndOverloads(t *testing.T) {
	source := `import io;
import reflect;
func tag(any f): any {
    return func(any ...a): any {
        io.println("pre ${a}");
        return f(...a);
    };
}
func label(any f, string s): any {
    return func(any ...a): any {
        io.println("label ${s}");
        return f(...a);
    };
}
func keep(any f): any { return f; }
class N {
    int a;
    int b;
    @tag
    @label("outer")
    @keep
    @Meta("n")
    func N(int a, int b = 7) { this.a = a; this.b = b; }
}
class Over {
    string kind = "";
    @tag
    func Over(int x) { this.kind = "int"; }
    func Over(string s) { this.kind = "string"; }
}
class Box<T> {
    T item;
    @tag
    func Box(T item) { this.item = item; }
}
io.println(N(1).b);
io.println(N(b: 2, a: 1).b);
list<any> spread = [5, 6];
io.println(N(...spread).a);
io.println(Over(1).kind);
io.println(Over("x").kind);
Box<int> bx = Box(4);
io.println(reflect.typeBindings(bx));
list<any> made = [1, 2].map(func(int x): any { return N(x); });
io.println(made.map(func(any v): int { return v.a; }));
`
	ev, vm := parityOutputs(t, source)
	want := "pre [1, 7]\nlabel outer\n7\npre [1, 2]\nlabel outer\n2\npre [5, 6]\nlabel outer\n5\n" +
		"pre [1]\nint\nstring\npre [4]\n{\"T\": \"int\"}\n" +
		"pre [1, 7]\nlabel outer\npre [2, 7]\nlabel outer\n[1, 2]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityConstructorDecoratorWrapperControl(t *testing.T) {
	source := `import io;
func skip(any f): any {
    return func(any ...a): any { return null; };
}
func twice(any f): any {
    return func(any ...a): any {
        f(...a);
        f(...a);
        return null;
    };
}
func tag(any f): any {
    return func(any ...a): any { return f(...a); };
}
class U {
    int x = 5;
    @skip
    func U(int x) { this.x = x; }
}
class T {
    int n = 0;
    @twice
    func T() { this.n = this.n + 1; }
}
@immutable
class Im {
    int v;
    @tag
    func Im(int v) { this.v = v; }
}
class Res {
    @tag
    func Res() { io.println("open"); }
    func ~Res() { io.println("close"); }
}
class Bad extends Error {
    int code;
    @tag
    func Bad(string m, int code) { parent(m); this.code = code; }
}
class Thrower {
    @tag
    func Thrower(int x) {
        if (x > 1) {
            throw ValueError("too big ${x}");
        }
    }
}
io.println(U(9).x);
io.println(T().n);
any im = Im(2);
try {
    im.v = 3;
} catch (Error e) {
    io.println(e.message);
}
func scoped(): void {
    Res r = Res();
    del r;
}
scoped();
try {
    throw Bad("boom", 7);
} catch (Bad e) {
    io.println("${e.message} ${e.code}");
}
try {
    Thrower(5);
} catch (ValueError e) {
    io.println(e.message);
}
`
	ev, vm := parityOutputs(t, source)
	want := "5\n2\ncannot modify frozen instance of Im\nopen\nclose\nboom 7\ntoo big 5\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityConstructorDecoratorUncaughtThrow(t *testing.T) {
	source := `import io;
func tag(any f): any {
    return func(any ...a): any { return f(...a); };
}
class Thrower {
    @tag
    func Thrower(int x) { throw ValueError("too big ${x}"); }
}
Thrower(9);
`
	_, _, evErr, vmErr := parityModulesDirWithErrors(t, t.TempDir(), source)
	if evErr == nil || vmErr == nil || evErr.Error() != vmErr.Error() || !strings.Contains(vmErr.Error(), "too big 9") {
		t.Fatalf("evaluator %v, vm %v", evErr, vmErr)
	}
}

func TestParityConstructorDecoratorCrossModule(t *testing.T) {
	donor := `module ctordecdonor;
export list<string> events = [];
export func traced(any f): any {
    return func(any ...a): any {
        events.push("traced ${a}");
        return f(...a);
    };
}
export class Root {
    int r = 0;
    func Root() { events.push("Root()"); this.r = 1; }
}
export class Base extends Root {
    int b = 0;
    @traced
    func Base() { events.push("Base()"); this.b = 1; }
}
export class Base2 extends Root {
    int b = 0;
    @traced
    func Base2(int b) { parent(); events.push("Base2(int)"); this.b = b; }
}
export class Plain {
    func Plain() { events.push("Plain()"); }
}
export func drain(): list<string> {
    list<string> out = events.copy();
    events.clear();
    return out;
}
`
	dir := writeParityModules(t, map[string]string{"ctordecdonor.gb": donor})
	source := `import io;
import ctordecdonor as donor;
from ctordecdonor import traced, Base, Plain;
func local(any f): any {
    return func(any ...a): any {
        donor.events.push("local ${a}");
        return f(...a);
    };
}
class Child extends Base {
    func Child(int c) { donor.events.push("Child body"); }
}
class Child2 extends donor.Base2 {
    func Child2() { parent(9); donor.events.push("Child2 body"); }
}
class Child3 extends Plain {
    @local
    func Child3(int c) { donor.events.push("Child3 body"); }
}
class Child4 extends Base {}
class Own {
    int v = 0;
    @traced
    func Own(int v) { this.v = v; }
}
Base();
io.println(donor.drain());
io.println(donor.Base2(b: 5).b);
io.println(donor.drain());
Child(3);
io.println(donor.drain());
Child2();
io.println(donor.drain());
Child3(4);
io.println(donor.drain());
Child4();
io.println(donor.drain());
io.println(Own(7).v);
io.println(donor.drain());
any cls = donor.Base2;
io.println(cls(2).b);
io.println(donor.drain());
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := strings.Join([]string{
		`["Root()", "traced []", "Base()"]`,
		"5",
		`["traced [5]", "Root()", "Base2(int)"]`,
		`["Root()", "traced []", "Base()", "Child body"]`,
		`["traced [9]", "Root()", "Base2(int)", "Child2 body"]`,
		`["Plain()", "local [4]", "Child3 body"]`,
		`["Root()", "traced []", "Base()"]`,
		"7",
		`["traced [7]"]`,
		"2",
		`["traced [2]", "Root()", "Base2(int)"]`,
	}, "\n") + "\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityConstructorDecoratorConcurrentConstruction(t *testing.T) {
	source := `import io;
import async;
func tag(any f): any {
    return func(any ...a): any { return f(...a); };
}
class G {
    int g = 0;
    func G() { this.g = this.g + 1; }
}
class P extends G {
    int p = 0;
    @tag
    func P(int p) { this.p = p; }
}
async func build(int i): int {
    P made = P(i);
    return made.p + made.g;
}
list<any> tasks = [];
for (int i in range(0, 40)) {
    tasks.push(build(i));
}
int total = 0;
for (any t in tasks) {
    total = total + await t;
}
io.println(total);
`
	ev, vm := parityOutputs(t, source)
	want := "861\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
