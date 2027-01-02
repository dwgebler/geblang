package bytecode_test

import (
	"strings"
	"testing"
)

const functionCollectionsDonor = `module don;
import io; import errors;
int hits = 0; list<any> kept = [];
export func run(any c): any { return c["f"](2); }
export func runAt(any c, any k, any ...a): any { return c[k](...a); }
export func deep(any c): any { return c["a"][0]["f"](3); }
export func each(any c): list<any> { return c.map(func(any f): any { return f(1); }); }
export func forin(any c): int { int t = 0; for (f in c) { t += f(1) as int; } return t; }
export func keep(any c): void { kept.push(c); }
export func callKept(): any { return kept[kept.length() - 1]["f"](5); }
export func back(any c): any { return c["f"]; }
export func same(any c, any f): bool { return c["f"] == f; }
export func id(any c): any { return c; }
export func put(any c): void { c["g"] = func(int n): int { hits++; return n * 100 + hits; }; }
export func kind(any c): string { return "${typeof(c["f"])} ${c["f"] instanceof func}"; }
export async func later(any c): any { return c["f"](7); }
export func gen(any c): generator<any> { yield c["f"](8); yield c["f"](9); }
export func fails(any c): string { try { return "${c["f"](0)}"; } catch (Error e) { string o = e.message; for (f in errors.frames(e)) { o += " ${f["function"]}:${f["line"]}"; } return o; } }
export func named(any c): any { return c["f"](b: 1, a: 2); }
export func sorted(any c): any { return [3, 1, 2].sorted(c["cmp"]); }
export func typed(dict<string, func> c): any { return c["f"](4); }
export class Keep { any c; func Keep(any c) { this.c = c; } func go(int n): any { return this.c["f"](n); } static func st(any c): any { return c["f"](6); } }
export class Base { func all(any c): any { return c["f"](1) as int + this.own(c) as int; } func own(any c): any { return 0; } }
`

const functionCollectionsMiddle = `module mid;
import don;
int seen = 0;
export func pass(any c): any { return don.run(c); }
export func add(any c): any { c["f2"] = func(int n): int { seen += n; return seen; }; return don.runAt(c, "f2", 4); }
`

const functionCollectionsMain = `import io; import don; import mid; import async; import errors;
int count = 0; list<int> log = [];
func top(int n): int { count += n; log.push(n); return count; }
func two(int a, int b = 5): int { return a * 10 + b; }
func over(int n): string { return "int"; }
func over(string s): string { return "str"; }
func wrap(func f): func { return func(any ...a): any { return f(...a); }; }
@wrap func dec(int n): int { count += 1000; return n; }
func gene<T>(T x): string { return "${x}"; }
func bad(int n): int { throw ValueError("bad ${n}"); }
async func task(int n): int { count += n; return count; }
func seq(int n): generator<int> { yield n; yield n + 1; }
class P { int v = 1; func m(int n): int { this.v += n; return this.v; } static func s(int n): int { return n * 7; } func __invoke(int n): int { this.v += n; return -this.v; } }
class K extends don.Base { func own(any c): any { return c["f"](100); } }
func show(string n, any v): void { io.println("${n}: ${v} count=${count} log=${log}"); }
int local = 0; let clo = func(int n): int { local += n; return local; };
func outer(): any { int up = 10; let inc = func(int n): int { up += n; return up; }; don.run({"f": inc}); don.run({"f": inc}); return up; }
let p = P();
show("top", don.run({"f": top})); show("clo", don.run({"f": clo})); io.println(local); show("outer", outer());
show("over", don.run({"f": over})); show("dec", don.run({"f": dec})); show("gene", don.run({"f": gene})); show("m", don.run({"f": p.m})); show("s", don.run({"f": P.s})); show("inv", don.run({"f": p})); io.println(p.v);
show("native", don.runAt({"f": io.println}, "f", "hello")); show("class", don.runAt({"f": P}, "f").v);
show("deep", don.deep({"a": [{"f": top}]})); show("each", don.each([top, clo, p.m, dec])); show("forin", don.forin([top, clo]));
don.keep({"f": top}); show("kept", don.callKept()); let b = don.back({"f": top}); show("back", b(1)); io.println(b == top); io.println(don.same({"f": top}, top)); io.println(don.same({"f": clo}, clo));
let d = {"f": top}; let e = don.id(d); e["x"] = 1; io.println(d.length()); don.put(d); show("put", d["g"](3)); show("put2", don.runAt(d, "g", 3)); io.println(d.keys());
io.println(don.kind({"f": top})); io.println(don.kind({"f": clo})); io.println(don.kind({"f": p.m}));
show("later", await don.later({"f": top})); for (x in don.gen({"f": top})) { show("gen", x); }
io.println(don.fails({"f": bad})); io.println(don.fails({"f": func(int n): int { return bad(n + 1); }})); show("named", don.named({"f": two}));
show("sorted", don.sorted({"cmp": func(int a, int b): int { count++; return b - a; }})); show("typed", don.typed({"f": top}));
let k = don.Keep({"f": clo}); k.go(1); show("keep", k.go(1)); io.println(local); show("st", don.Keep.st({"f": top})); show("sub", K().all({"f": top}));
show("pass", mid.pass({"f": top})); let dd = {"f": top}; show("add", mid.add(dd)); show("add2", dd["f2"](1)); show("add3", don.runAt(dd, "f2", 1));
show("task", await don.run({"f": task})); for (x in don.run({"f": seq})) { show("seq", x); }
show("reent", don.run({"f": func(int n): any { return don.run({"f": func(int m): any { count += m; return don.run({"f": top}); }}); }}));
show("set", don.each({top}.toList())); show("optional", don.runAt({"f": two}, "f", 3)); show("spread", don.runAt({"f": two}, "f", ...[1, 2]));
func inner(): any { int z = 1; let f = func(int n): int { z *= 2; return z; }; let c = {"f": f}; don.keep(c); don.callKept(); f(0); don.callKept(); return z; } show("inner", inner());
`

func TestFunctionsInsideCollections_CalledByAnotherModule_RunAgainstTheirOwn(t *testing.T) {
	// Arrange
	dir := writeParityModules(t, map[string]string{"don.gb": functionCollectionsDonor, "mid.gb": functionCollectionsMiddle})

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, functionCollectionsMain)

	// Assert
	if vm != ev {
		t.Fatalf("evaluator %q, vm %q", ev, vm)
	}
	for _, want := range []string{"top: 2 count=2 log=[2]", "m: 3 ", "deep: ", "inner: 8 ", "true\ntrue\ntrue\n"} {
		if !strings.Contains(vm, want) {
			t.Errorf("output lacks %q: %q", want, vm)
		}
	}
}
