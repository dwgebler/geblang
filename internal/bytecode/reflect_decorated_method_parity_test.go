package bytecode_test

import "testing"

func TestReflectMethodOfDecoratedMethodOnBothBackends(t *testing.T) {
	source := `import io;
import reflect;
func twice(func f): func { return func(any ...args): any { return f(...args) * 2; }; }
func plus1(func f): func { return func(any ...args): any { return f(...args) + 1; }; }
class Base {
    int k = 0;
    /** Doc for dec. */
    @twice func dec(int a, int b = 3): int { return a + b + this.k; }
    @twice @plus1 func stacked(int a): int { return a + this.k; }
    @twice async func later(int a): int { return a + this.k; }
    @twice static func sdec(int a): int { return a; }
    @twice func over(int a): int { return a + this.k; }
    @twice func over(string a): int { return a.length(); }
    @twice static func sover(int a): int { return a; }
    @twice static func sover(string a): int { return a.length(); }
}
class Kid extends Base { func Kid() { this.k = 100; } }
class Override extends Base {
    @plus1 func dec(int a, int b = 3): int { return a - b; }
}
enum Mode { On, Off;
    @twice func m(int a): int { return a; }
}
func show(any f): void {
    io.println([reflect.parameters(f).map(func(any p): string { return "${p["name"]}:${p["type"]}:${p["variadic"]}:${p["hasDefault"]}"; }), reflect.returnType(f)]);
}
let m = reflect.method(Kid(), "dec");
io.println([m(4), m(4, 5), m(4, b: 6), m(...[1, 2]), m(a: 1)]);
show(m);
io.println(reflect.doc(m));
let st = reflect.method(Kid(), "stacked");
io.println(st(1));
show(st);
let lt = reflect.method(Kid(), "later");
io.println(await lt(1));
show(lt);
let u = reflect.method(Base, "dec");
io.println([u(Kid(), 4), u(Base(), 4, b: 1)]);
show(u);
let ov = reflect.method(Kid(), "over");
io.println([ov(2), ov("abc")]);
show(ov);
let uo = reflect.method(Base, "over");
io.println([uo(Kid(), 2), uo(Kid(), "abcd")]);
let s = reflect.staticMethod(Base, "sdec");
io.println(s(4));
show(s);
let so = reflect.staticMethod(Kid, "sover");
io.println([so(4), so("ab")]);
show(so);
let o = reflect.method(Override(), "dec");
io.println([o(10), o(10, 1)]);
show(o);
io.println(reflect.method(Base, "dec")(Override(), 10));
let em = reflect.method(Mode.On, "m");
io.println(em(5));
show(em);
io.println([Kid().dec(4), Kid().stacked(1), Kid().over(2), Base.sdec(4)]);
let mv = Kid().dec;
show(mv);
io.println(mv(4, b: 1));
`
	want := "[214, 218, 220, 206, 208]\n[[\"a:int:false:false\", \"b:int:false:true\"], \"int\"]\nDoc for dec.\n204\n[[\"a:int:false:false\"], \"int\"]\n202\n[[\"a:int:false:false\"], \"int\"]\n[214, 10]\n[[\"a:int:false:false\", \"b:int:false:true\"], \"int\"]\n[204, 6]\n[[\"a:int:false:false\"], \"int\"]\n[204, 8]\n8\n[[\"a:int:false:false\"], \"int\"]\n[8, 4]\n[[\"a:int:false:false\"], \"int\"]\n[8, 10]\n[[\"a:int:false:false\", \"b:int:false:true\"], \"int\"]\n8\n10\n[[\"a:int:false:false\"], \"int\"]\n[214, 204, 204, 8]\n[[\"a:int:false:false\", \"b:int:false:true\"], \"int\"]\n210\n"
	ev, vm := parityOutputs(t, source)
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}

func TestReflectMethodOfDecoratedMethodCrossModuleOnBothBackends(t *testing.T) {
	modules := map[string]string{"rmdonor.gb": `module rmdonor;
export func twice(func f): func { return func(any ...args): any { return f(...args) * 2; }; }
export class Box {
    int k = 1;
    /** Box doc. */
    @twice func dec(int a, int b = 3): int { return a + b + this.k; }
    @twice static func sdec(int a): int { return a; }
}
`}
	source := `import io;
import reflect;
import rmdonor;
from rmdonor import twice;
class Kid extends rmdonor.Box {}
class Local { @twice func dec(int a): int { return a; } }
func show(any f): void {
    io.println([reflect.parameters(f).map(func(any p): string { return "${p["name"]}:${p["type"]}"; }), reflect.returnType(f), reflect.doc(f), reflect.location(f)]);
}
let m = reflect.method(Kid(), "dec");
io.println([m(4), m(4, b: 0)]);
show(m);
let b = reflect.method(rmdonor.Box(), "dec");
io.println(b(1));
show(b);
let u = reflect.method(rmdonor.Box, "dec");
io.println(u(Kid(), 1));
show(u);
let s = reflect.staticMethod(Kid, "sdec");
io.println(s(3));
show(s);
let l = reflect.method(Local(), "dec");
io.println(l(3));
show(l);
show(Local().dec);
show(Kid().dec);
`
	want := "[16, 10]\n[[\"a:int\", \"b:int\"], \"int\", \"Box doc.\", {\"column\": 42, \"line\": 2, \"module\": \"rmdonor\"}]\n10\n[[\"a:int\", \"b:int\"], \"int\", \"Box doc.\", {\"column\": 42, \"line\": 2, \"module\": \"rmdonor\"}]\n10\n[[\"a:int\", \"b:int\"], \"int\", \"Box doc.\", {\"column\": 42, \"line\": 2, \"module\": \"rmdonor\"}]\n6\n[[\"a:int\"], \"int\", null, {\"column\": 42, \"line\": 2, \"module\": \"rmdonor\"}]\n6\n[[\"a:int\"], \"int\", null, {\"column\": 42, \"line\": 2, \"module\": \"rmdonor\"}]\n[[\"a:int\"], \"int\", null, {\"column\": 42, \"line\": 2, \"module\": \"rmdonor\"}]\n[[\"a:int\", \"b:int\"], \"int\", \"Box doc.\", {\"column\": 42, \"line\": 2, \"module\": \"rmdonor\"}]\n"
	ev, vm := parityModuleOutputs(t, modules, source)
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
