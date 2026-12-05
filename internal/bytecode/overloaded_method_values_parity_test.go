package bytecode_test

import "testing"

const overloadedMethodValuesSource = `import io;
import reflect;

class Base {
    func fmt(string s): string { return "base-str:" + s; }
    func fmt(bool b): string { return "base-bool"; }
    static func make(int n): string { return "make-int"; }
    static func make(string s): string { return "make-str"; }
}
class Mid extends Base {
    func fmt(int n, int pad = 2): string { return "mid-int${n}/${pad}"; }
}
class Kid extends Mid {
    func fmt(string s): string { return "kid-str:" + s; }
    func fmt(decimal v): string { return "kid-dec"; }
    static func make(bool b): string { return "kid-make-bool"; }
}
class Single {
    func only(int n): string { return "only${n}"; }
}
class Holder {
    any cb;
    func Holder(any cb) { this.cb = cb; }
    func run(any v): any { any c = this.cb; return c(v); }
}
enum Color {
    Red;
    func paint(string s): string { return "paint-str:" + s; }
    func paint(int n): string { return "paint-int:${n}"; }
}
func apply(any f, any v): any { return f(v); }

Kid k = Kid();
any f = k.fmt;
io.println(f("x"));
io.println(f(true));
io.println(f(n: 4, pad: 7));
io.println(f(4, pad: 9));
list<any> spread = [5, 6];
io.println(f(...spread));
io.println(["a", 1].map(f));
io.println(apply(f, "y"));
io.println(Holder(f).run("held"));
Base asBase = k;
any g = asBase.fmt;
io.println(g(false));
any mk = Kid.make;
io.println(mk(1));
io.println(mk("s"));
io.println(mk(true));
io.println(mk(n: 2));
io.println([1, "z"].map(Base.make));
io.println(Kid.make is Kid.make);
io.println(f is f);
io.println(k.fmt is k.fmt);
io.println(typeof(f));
io.println(f);
io.println(mk);
io.println(reflect.location(f));
io.println(reflect.location(mk));
io.println(reflect.returnType(f));
io.println(reflect.parameters(mk));
any bad = [1];
try { mk(bad); } catch (Error e) { io.println(e.message); }
try { Base().fmt(bad); } catch (Error e) { io.println(e.message); }
try { any bf = Base().fmt; bf(bad); } catch (Error e) { io.println(e.message); }
any rm = reflect.method(k, "fmt");
io.println(rm(n: 1));
io.println([true, 3].map(rm));
any um = reflect.method(Kid, "fmt");
io.println(um(k, true));
io.println(um(k, 2, pad: 3));
any sm = reflect.staticMethod(Kid, "make");
io.println(sm(false));
io.println(sm("q"));
any p = Color.Red.paint;
io.println(p("a"));
io.println(p(2));
io.println(Color.Red.paint(3));
any so = Single().only;
io.println(so(1));
io.println(reflect.location(so) != null);
io.println(reflect.parameters(so));
`

const overloadedMethodValuesWant = `kid-str:x
base-bool
mid-int4/7
mid-int4/9
mid-int5/6
["kid-str:a", "mid-int1/2"]
kid-str:y
kid-str:held
base-bool
make-int
make-str
kid-make-bool
make-int
["make-int", "make-str"]
true
true
false
func
<func fmt>
<func make>
null
null
string
[{"class": null, "elementClass": null, "hasDefault": false, "name": "b", "type": "bool", "valueClass": null, "variadic": false}]
no matching overload for Kid.make
no matching overload for Base.fmt
no matching overload for Base.fmt
mid-int1/2
["base-bool", "mid-int3/2"]
base-bool
mid-int2/3
kid-make-bool
make-str
paint-str:a
paint-int:2
paint-int:3
only1
true
[{"class": null, "elementClass": null, "hasDefault": false, "name": "n", "type": "int", "valueClass": null, "variadic": false}]
`

// TestParityOverloadedMethodValues pins that method and static method values of an overloaded name select the overload per call, like a direct call.
func TestParityOverloadedMethodValues(t *testing.T) {
	ev, vm := parityOutputs(t, overloadedMethodValuesSource)
	if ev != vm {
		t.Fatalf("evaluator/VM mismatch:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != overloadedMethodValuesWant {
		t.Fatalf("wrong output:\n%s\nwant:\n%s", vm, overloadedMethodValuesWant)
	}
}

const overloadedMethodValuesDonor = `module ovvaldonor;

export class Formatter {
    func format(string s): string { return "str:" + s; }
    func format(int n, int pad = 0): string { return "int:${n}/${pad}"; }
    static func make(string s): string { return "smake:" + s; }
    static func make(int n): string { return "imake:${n}"; }
}

export func formatterValue(): any {
    return Formatter().format;
}

export func applyAll(any f, list<any> xs): list<any> {
    return xs.map(f);
}
`

const overloadedMethodValuesCrossSource = `import io;
import reflect;
import ovvaldonor as donor;

class Loud extends donor.Formatter {
    func format(bool b): string { return "LOUD-bool"; }
    static func make(bool b): string { return "bmake"; }
}
class Local {
    func pick(int n): string { return "local-int"; }
    func pick(string s): string { return "local-str"; }
}

any f = donor.Formatter().format;
io.println(f("a"));
io.println(f(n: 3, pad: 4));
io.println([1, "b"].map(f));
any lf = Loud().format;
io.println(lf(true));
io.println(lf("c"));
io.println(lf(n: 6, pad: 1));
io.println([true, "d", 7].map(lf));
any dv = donor.formatterValue();
io.println(dv(8));
io.println(donor.applyAll(Local().pick, [1, "z"]));
io.println(donor.applyAll(lf, [false, 9]));
any sm = donor.Formatter.make;
io.println(sm(3));
any lsm = Loud.make;
io.println(lsm(true));
io.println(lsm("t"));
io.println(lsm(n: 5));
any rm = reflect.method(Loud(), "format");
io.println(rm(n: 1, pad: 2));
any rs = reflect.staticMethod(Loud, "make");
io.println(rs("u"));
io.println(reflect.location(lf));
any bad = [1];
try { lf(bad); } catch (Error e) { io.println(e.message); }
`

const overloadedMethodValuesCrossWant = `str:a
int:3/4
["int:1/0", "str:b"]
LOUD-bool
str:c
int:6/1
["LOUD-bool", "str:d", "int:7/0"]
int:8/0
["local-int", "local-str"]
["LOUD-bool", "int:9/0"]
imake:3
bmake
smake:t
imake:5
int:1/2
smake:u
null
no matching overload for Loud.format
`

// TestParityOverloadedMethodValuesCrossModule covers overload-set values whose overloads, or callers, live in another module.
func TestParityOverloadedMethodValuesCrossModule(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "ovvaldonor", overloadedMethodValuesDonor)
	ev, vm := parityOutputsModulesDir(t, dir, overloadedMethodValuesCrossSource)
	if ev != vm {
		t.Fatalf("evaluator/VM mismatch:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != overloadedMethodValuesCrossWant {
		t.Fatalf("wrong output:\n%s\nwant:\n%s", vm, overloadedMethodValuesCrossWant)
	}
}

// TestParityDecoratedOverloadSetMethodValue pins that a method value of a decorated overload set selects per call and runs the decorator.
func TestParityDecoratedOverloadSetMethodValue(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
func wrap(any next): any { return func(any x): any { return "w(" + next(x) + ")"; }; }
class Svc {
    @wrap
    func m(int x): string { return "int:${x}"; }
    func m(string s): string { return "str:${s}"; }
}
let f = Svc().m;
io.println(f(7));
io.println(f("s"));
`)
	if ev != vm || vm != "w(int:7)\nstr:s\n" {
		t.Fatalf("evaluator %q, vm %q", ev, vm)
	}
}
