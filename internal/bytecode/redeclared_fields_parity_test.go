package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const redeclaredFieldsHelpers = `import io;
import json;
import reflect;

func show(any v): string { return v instanceof string ? "${v}" : json.stringify(v); }
func t(string label, callable f) {
    try { io.println("${label}: ${show(f())}"); } catch (Error e) { io.println("${label}: ${e.message}"); }
}
func made(any v): any { io.println("made ${v}"); return v; }
func tag(any v): any { io.println("tag ${v}"); return v; }
`

func TestParityRedeclaredFields(t *testing.T) {
	cases := []struct{ name, source, want string }{
		{"initial values", `
class A { any first = 1; any kind = 5; any last = 3; }
class B extends A { string own = "b"; string kind = "s"; }
class C extends B { int kind = 9; }
class N extends A { string kind; }
class NC extends N {}
class Nul { any kind = null; }
class NulB extends Nul { string kind; }
class Same extends A { any kind = 6; }
t("A", () => A());
t("B", () => B());
t("C", () => C());
t("N", () => N());
t("NC", () => NC());
t("NulB", () => NulB());
t("Same", () => Same());
t("again", () => [B(), A()]);
`, `A: {"first":1,"kind":5,"last":3}
B: {"first":1,"kind":"s","last":3,"own":"b"}
C: {"first":1,"kind":9,"last":3,"own":"b"}
N: {"first":1,"kind":null,"last":3}
NC: {"first":1,"kind":null,"last":3}
NulB: {"kind":null}
Same: {"first":1,"kind":6,"last":3}
again: [{"first":1,"kind":"s","last":3,"own":"b"},{"first":1,"kind":5,"last":3}]
`},
		{"replaced initialiser does not run", `
func boom(): any { throw RuntimeError("boom"); }
class A { any kind = made("A"); any other = made("other"); }
class B extends A { string kind = "b"; }
class C extends A { any kind = made("C"); }
class T { any kind = boom(); }
class TB extends T { any kind = "ok"; }
t("B", () => B());
t("C", () => C());
t("A", () => A());
t("TB", () => TB());
t("T", () => T());
`, `made other
B: {"kind":"b","other":"other"}
made other
made C
C: {"kind":"C","other":"other"}
made A
made other
A: {"kind":"A","other":"other"}
TB: {"kind":"ok"}
T: boom
`},
		{"containers are fresh", `
class A { any items = [1, 2]; any index = {"a": 1}; }
class B extends A { list<string> items = ["a"]; dict<string, int> index = {"z": 1}; }
t("B", () => { let b = B(); b.items.push("b"); b.index["q"] = 2; return [b, B()]; });
`, `B: [{"index":{"z":1,"q":2},"items":["a","b"]},{"index":{"z":1},"items":["a"]}]
`},
		{"later writes are still checked", `
class A {
    any kind = 1;
    func set(any v): void { this.kind = v; }
    func get(): any { return this.kind; }
}
class B extends A { string kind = "b"; }
class Ctor { any kind = 1; func Ctor() { this.kind = 6; } }
class CtorS extends Ctor { string kind = "x"; }
class CtorI extends Ctor { int kind = 2; }
class Arg { any kind = 1; func Arg(any kind) { this.kind = kind; } }
class ArgB extends Arg { string kind = "x"; func ArgB(any kind) { parent(kind); } }
class ArgC extends Arg { string kind = "x"; func ArgC(string kind) { this.kind = kind; parent("p"); } }
t("get", () => B().get());
t("set", () => { let b = B(); b.set("v"); return b; });
t("set bad", () => { let b = B(); b.set(4); return b; });
t("CtorS", () => CtorS());
t("CtorI", () => CtorI());
t("ArgB", () => ArgB("z"));
t("ArgB bad", () => ArgB(3));
t("ArgC", () => ArgC("z"));
`, `get: b
set: {"kind":"v"}
set bad: cannot assign int to string field B.kind
CtorS: cannot assign int to string field CtorS.kind
CtorI: {"kind":6}
ArgB: {"kind":"z"}
ArgB bad: cannot assign int to string field ArgB.kind
ArgC: {"kind":"p"}
`},
		{"decorators of the nearest declaration", `
class A { @tag any kind = 5; }
class B extends A { string kind = "plain"; }
class C extends B { @tag string kind = "deco"; }
class Case extends A { any Kind = 1; }
t("B", () => { let b = B(); b.kind = "w"; return b; });
t("C", () => { let c = C(); c.kind = "w"; return c; });
t("A", () => { let a = A(); a.kind = "w"; return a; });
t("Case", () => { let c = Case(); c.kind = "w"; c.Kind = 2; return c; });
`, `B: {"kind":"w"}
tag deco
tag w
C: {"kind":"w"}
tag 5
tag w
A: {"kind":"w"}
tag 5
tag w
Case: {"Kind":2,"kind":"w"}
`},
		{"interface fields keep the inherited declaration", `
interface Kinded { any kind; }
class A { @tag any kind = 1; }
class B extends A implements Kinded {}
class C extends B { string kind = "c"; }
t("B", () => { let b = B(); b.kind = 2; return b; });
t("C", () => C());
`, `tag 1
tag 2
B: {"kind":2}
C: {"kind":"c"}
`},
		{"class forms", `
type Name = string;
class A { any kind = 5; }
class Alias extends A { Name kind = "al"; }
class Wide extends A { decimal kind = 3; }
class Named extends A { ?A kind = A(); }
class Cased { any Kind = 1; any kind = 2; }
class CasedB extends Cased { string kind = "low"; }
class Box<T> { T v = 1; any w = made("w"); }
class BoxS extends Box<string> { string v = "bs"; string w = "ww"; }
class Gen<T> extends A { ?T kind = null; }
class Once { any kind = 1; }
class OnceB extends Once { @immutable string kind; func OnceB() { this.kind = "once"; } }
@immutable class Fixed { any kind = 1; }
class FixedB extends Fixed { string kind = "f"; }
class Stat { static any kind = 5; }
class StatB extends Stat { static string kind = "s"; }
class E1 extends Error { any kind = made(5); func E1(string m) { parent(m); } }
class E2 extends E1 { string kind = "e2"; func E2(string m) { parent(m); } }
t("Alias", () => Alias());
t("Wide", () => Wide());
t("Named", () => Named());
t("CasedB", () => CasedB());
t("BoxS", () => BoxS());
t("Gen", () => Gen<int>());
t("OnceB", () => OnceB());
t("OnceB write", () => { let o = OnceB(); o.kind = "again"; return o; });
t("FixedB", () => FixedB());
t("FixedB write", () => { let f = FixedB(); f.kind = "again"; return f; });
t("Stat", () => [Stat.kind, StatB.kind]);
t("E2", () => { try { throw E2("m"); } catch (E1 e) { return [e.message, e.kind]; } return ""; });
`, `Alias: {"kind":"al"}
Wide: {"kind":3.0}
Named: {"kind":{"kind":5}}
CasedB: {"Kind":1,"kind":"low"}
BoxS: {"v":"bs","w":"ww"}
Gen: {"kind":null}
OnceB: {"kind":"once"}
OnceB write: cannot modify immutable field kind of OnceB
FixedB: {"kind":"f"}
FixedB write: cannot modify frozen instance of FixedB
Stat: [5,"s"]
E2: ["m","e2"]
`},
		{"parseAs and reflection", `
class A { any first = 1; any kind = 5; }
class B extends A { string kind = "s"; }
class N extends A { string kind; }
func names(any target): string {
    let out = "";
    for (f in reflect.fields(target)) { out += "${f["name"]}:${f["type"]}:${f["hasDefault"]} "; }
    return out;
}
t("given", () => json.parseAs("{\"kind\":\"q\"}", B));
t("default", () => json.parseAs("{}", B));
t("bad", () => json.parseAs("{\"kind\":1}", B));
t("required", () => json.parseAs("{}", N));
t("fields", () => names(B));
`, `given: {"first":1,"kind":"q"}
default: {"first":1,"kind":"s"}
bad: cannot assign int to string field B.kind
required: N.kind is required
fields: kind:string:true 
`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			source := redeclaredFieldsHelpers + tc.source

			// Act
			evaluated, compiled := parityOutputsStdlib(t, source)

			// Assert
			if evaluated != tc.want {
				t.Fatalf("evaluator output:\n%s\nwant:\n%s", evaluated, tc.want)
			}
			if compiled != tc.want {
				t.Fatalf("vm output:\n%s\nwant:\n%s", compiled, tc.want)
			}
		})
	}
}

const redeclaredFieldsBaseModule = `module redecl_base;
import io;

func note(any v): any { io.println("note ${v}"); return v; }

export class Base { any kind = note("base"); any other = "o"; any nul = null; }
export class Near extends Base { string kind = "near"; string nul = "n"; }
export class Marked { @note any kind = 1; @note static any shared = 1; }
export class Unmarked extends Marked { any kind = 2; static any shared = 2; }
export class Fault extends Error { any code = note(1); func Fault(string m) { parent(m); } }
`

const redeclaredFieldsMidModule = `module redecl_mid;
import redecl_base as base;

export class Through extends base.Base { string extra = "e"; }
export class Again extends base.Base { int kind = 7; }
`

func TestParityRedeclaredFieldsAcrossModules(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	for name, source := range map[string]string{"redecl_base.gb": redeclaredFieldsBaseModule, "redecl_mid.gb": redeclaredFieldsMidModule} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	source := redeclaredFieldsHelpers + `
import redecl_base as base;
import redecl_mid as mid;

class Direct extends base.Base { int kind = 3; }
class Second extends base.Near { int kind = 4; }
class Third extends mid.Through { int kind = 5; }
class Fourth extends mid.Again { string kind = "six"; }
class Fifth extends Fourth { ?int kind = 8; string other = "mine"; }
class Plain extends mid.Through {}
class Bare extends base.Marked { string kind = "bare"; }
class Kept extends base.Marked {}
class Fault extends base.Fault { string code = "f"; func Fault(string m) { parent(m); } }
t("Direct", () => Direct());
t("Second", () => Second());
t("Third", () => Third());
t("Fourth", () => Fourth());
t("Fifth", () => Fifth());
t("Near", () => base.Near());
t("Again", () => mid.Again());
t("Plain", () => Plain());
t("Bare", () => { let b = Bare(); b.kind = "w"; return b; });
t("Unmarked", () => { let u = base.Unmarked(); u.kind = "w"; return u; });
t("Kept", () => { let k = Kept(); k.kind = "w"; return k; });
t("static", () => { base.Unmarked.shared = 3; base.Marked.shared = 4; return [base.Unmarked.shared, base.Marked.shared]; });
t("Fault", () => { let f = Fault("m"); return [f.message, f.code]; });
t("parseAs", () => json.parseAs("{\"kind\":\"q\"}", Fourth));
`
	want := `note 1
Direct: {"kind":3,"nul":null,"other":"o"}
Second: {"kind":4,"nul":"n","other":"o"}
Third: {"extra":"e","kind":5,"nul":null,"other":"o"}
Fourth: {"kind":"six","nul":null,"other":"o"}
Fifth: {"kind":8,"nul":null,"other":"mine"}
Near: {"kind":"near","nul":"n","other":"o"}
Again: {"kind":7,"nul":null,"other":"o"}
note base
Plain: {"extra":"e","kind":"base","nul":null,"other":"o"}
Bare: {"kind":"w"}
Unmarked: {"kind":"w"}
note 1
note w
Kept: {"kind":"w"}
note 4
static: [3,4]
Fault: ["m","f"]
parseAs: {"kind":"q","nul":null,"other":"o"}
`

	// Act
	evaluated, compiled := parityOutputsModulesDir(t, dir, source)

	// Assert
	if evaluated != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", evaluated, want)
	}
	if compiled != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", compiled, want)
	}
}
