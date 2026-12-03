package bytecode_test

import "testing"

func TestParityReflectClassIsTheClassValue(t *testing.T) {
	source := `import io;
import reflect;
func show(string label, callable f) { try { io.println("${label}: ${f()}"); } catch (Error e) { io.println("${label}: ${typeof(e)}: ${e.message}"); } }
func tag(any value): any { return value; }
/** A point. */
@tag
class P { string a; int b; func P(string a, int b = 2) { this.a = a; this.b = b; } func sum(): string { return "${this.a}${this.b}"; } static func mk(): P { return P("st"); } }
class Q extends P { func Q(string a) { parent(a, 9); } }
class E extends Error {}
class EF extends RuntimeError { int code = 1; }
class B<T> { T v; func B(T v) { this.v = v; } }
enum Color { Red, Green }
interface Named { func name(): string; }
any rp = reflect.class("P");
any rq = reflect.class("Q");
any ee = reflect.class("E");
any ef = reflect.class("EF");
any rb = reflect.class("B");
any gv = 3;
any aliasP = P;
show("typeof", func(): any { return [typeof(rp), typeof(rq), typeof(ee), typeof(rb)]; });
show("string", func(): any { return "${rp}"; });
show("positional", func(): any { return rp("pos").sum(); });
show("named", func(): any { return rp(b: 5, a: "n").sum(); });
show("list spread", func(): any { return rp(...["ls", 3]).sum(); });
show("dict spread", func(): any { return rp(...{"a": "ds"}).sum(); });
show("subclass", func(): any { return rq("sub").sum(); });
show("instanceof", func(): any { return [rp("i") instanceof P, rq("i") instanceof P, typeof(rp("t"))]; });
show("equal", func(): any { return [rp == P, rq == Q, rp == Q, reflect.class("P") == reflect.class("P")]; });
show("static", func(): any { return rp.mk().sum(); });
show("error", func(): any { return [ee("boom").message, ee(message: "nb").message, ee(...["sb"]).message, ee(...{"message": "db"}).message]; });
show("error bad", func(): any { return ee(5).message; });
show("error fields", func(): any { let e = ef("f"); return [e.message, e.code]; });
show("throw", func(): any { try { throw ee("thrown"); } catch (E e) { return "caught ${e.message}"; } return ""; });
show("generic", func(): any { return rb(7).v; });
show("className", func(): any { return reflect.className(rp); });
show("decorators", func(): any { return reflect.hasDecorator(rp, "tag"); });
show("methods", func(): any { return [reflect.methods(rp), reflect.staticMethods(rp)]; });
show("parentClass", func(): any { return reflect.parentClass(rq) == P; });
show("constructors", func(): any { return reflect.constructors(rp)[0].length(); });
show("doc", func(): any { return reflect.doc(rp); });
show("method", func(): any { return reflect.method(rp, "sum")(P("m", 1)); });
show("class of class", func(): any { return [reflect.class(rp) == P, reflect.class(P("i")) == rp]; });
list<any> classes = [reflect.class("P"), reflect.class("E")];
show("listed", func(): any { return [classes[0]("l").sum(), classes[1]("le").message]; });
show("alias", func(): any { return reflect.class("aliasP") == P; });
show("enum", func(): any { return reflect.class("Color"); });
show("interface", func(): any { return reflect.class("Named"); });
show("function", func(): any { return reflect.class("show"); });
show("global", func(): any { return reflect.class("gv"); });
show("local", func(): any { any loc = 4; return reflect.class("loc"); });
string dyn = "Color";
show("dynamic", func(): any { return reflect.class(dyn); });
show("fn of enum", func(): any { return reflect.function("Color"); });
show("fn of global", func(): any { return reflect.function("gv"); });
show("missing", func(): any { return [reflect.class("Nope"), reflect.class("p")]; });
`
	want := "typeof: [P, Q, E, B]\n" +
		"string: <class P>\n" +
		"positional: pos2\n" +
		"named: n5\n" +
		"list spread: ls3\n" +
		"dict spread: ds2\n" +
		"subclass: sub9\n" +
		"instanceof: [true, true, P]\n" +
		"equal: [true, true, false, true]\n" +
		"static: st2\n" +
		"error: [\"boom\", \"nb\", \"sb\", \"db\"]\n" +
		"error bad: RuntimeError: E message must be string\n" +
		"error fields: [\"f\", 1]\n" +
		"throw: caught thrown\n" +
		"generic: 7\n" +
		"className: P\n" +
		"decorators: true\n" +
		"methods: [[\"sum\"], [\"mk\"]]\n" +
		"parentClass: true\n" +
		"constructors: 2\n" +
		"doc: A point.\n" +
		"method: m1\n" +
		"class of class: [true, true]\n" +
		"listed: [\"l2\", \"le\"]\n" +
		"alias: true\n" +
		"enum: RuntimeError: reflect.class \"Color\" is Color, not class\n" +
		"interface: RuntimeError: reflect.class \"Named\" is interface, not class\n" +
		"function: RuntimeError: reflect.class \"show\" is func, not class\n" +
		"global: RuntimeError: reflect.class \"gv\" is int, not class\n" +
		"local: RuntimeError: reflect.class \"loc\" is int, not class\n" +
		"dynamic: RuntimeError: reflect.class \"Color\" is Color, not class\n" +
		"fn of enum: RuntimeError: reflect.function \"Color\" is Color, not function\n" +
		"fn of global: RuntimeError: reflect.function \"gv\" is int, not function\n" +
		"missing: [null, null]\n"
	ev, vm := parityOutputs(t, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityReflectClassValueAcrossModules(t *testing.T) {
	donor := `module rcvdonor;
import reflect;
export class DP { int x; func DP(int x = 4) { this.x = x; } func get(): int { return this.x; } static func make(): DP { return DP(8); } }
export class DE extends Error {}
export enum Shade { Light, Dark }
export func build(any cls): any { return cls(x: 6); }
export func local(): any { return reflect.class("DP"); }
export func isDP(any v): bool { return v instanceof DP; }
export func add(int a, int b = 1): int { return a + b; }
`
	main := `import io;
import math;
import reflect;
import rcvdonor;
from rcvdonor import DP, Shade;
func show(string label, callable f) { try { io.println("${label}: ${f()}"); } catch (Error e) { io.println("${label}: ${typeof(e)}: ${e.message}"); } }
class LP { int x; func LP(int x) { this.x = x * 10; } func get(): int { return this.x; } }
class Sub extends rcvdonor.DP {}
show("qualified", func(): any { let c = reflect.class("rcvdonor.DP"); return [typeof(c), c(x: 2).get(), c == rcvdonor.DP]; });
show("from import", func(): any { let c = reflect.class("DP"); return [typeof(c), c(3).get(), c == DP]; });
show("donor local", func(): any { let c = rcvdonor.local(); return [typeof(c), c(1).get(), c == rcvdonor.DP]; });
show("donor build", func(): any { return [rcvdonor.build(reflect.class("rcvdonor.DP")).get(), rcvdonor.build(reflect.class("LP")).get()]; });
show("donor instanceof", func(): any { return rcvdonor.isDP(reflect.class("rcvdonor.DP")(3)); });
show("donor static", func(): any { return reflect.class("rcvdonor.DP").make().get(); });
show("donor error", func(): any { return reflect.class("rcvdonor.DE")(...["de"]).message; });
show("subclass", func(): any { let c = reflect.class("Sub"); return [c().get(), reflect.parentClass(c) == rcvdonor.DP]; });
show("qualified enum", func(): any { return reflect.class("rcvdonor.Shade"); });
show("from enum", func(): any { return reflect.class("Shade"); });
show("qualified function", func(): any { return reflect.class("rcvdonor.build"); });
any m = reflect.module("rcvdonor");
show("module call", func(): any { return [m.add(1), m.add(b: 5, a: 1), m.add(...[2, 2]), reflect.module("rcvdonor").add(...{"a": 7})]; });
show("module class", func(): any { return [m.DP(x: 9).get(), m.build(m.DP).get()]; });
show("module missing", func(): any { return m.nope(1); });
any mm = reflect.module("math");
show("native module", func(): any { return [typeof(mm), mm.abs(-4)]; });
show("native missing", func(): any { return mm.nope(1); });
`
	want := "qualified: [DP, 2, true]\n" +
		"from import: [DP, 3, true]\n" +
		"donor local: [DP, 1, true]\n" +
		"donor build: [6, 60]\n" +
		"donor instanceof: true\n" +
		"donor static: 8\n" +
		"donor error: de\n" +
		"subclass: [4, true]\n" +
		"qualified enum: RuntimeError: reflect.class \"rcvdonor.Shade\" is Shade, not class\n" +
		"from enum: RuntimeError: reflect.class \"Shade\" is Shade, not class\n" +
		"qualified function: RuntimeError: reflect.class \"rcvdonor.build\" is func, not class\n" +
		"module call: [2, 6, 4, 8]\n" +
		"module class: [9, 6]\n" +
		"module missing: RuntimeError: module rcvdonor has no export nope\n" +
		"native module: [module, 4]\n" +
		"native missing: RuntimeError: module math has no export nope\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"rcvdonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
