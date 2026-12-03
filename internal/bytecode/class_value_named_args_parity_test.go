package bytecode_test

import "testing"

func TestParityNamedArgumentsThroughClassValues(t *testing.T) {
	source := `import io;
class E extends Error {}
class EF extends Error { int code = 1; }
class EC extends Error { int code; func EC(int code, string m = "dm") { parent(m); this.code = code; } }
class P { string a; int b; func P(string a, int b = 2) { this.a = a; this.b = b; } }
class O {
    string s;
    func O(int n) { this.s = "int ${n}"; }
    func O(string t, bool flag = false) { this.s = "str ${t} ${flag}"; }
}
class B<T> { T v; func B(T v) { this.v = v; } }
func deco(callable f): callable { return func(any ... args): any { io.println("deco ${args}"); return f(...args); }; }
class D { int n; @deco func D(int n, int m = 1) { this.n = n + m; } }
class Sub extends P {}
class NC {}
func show(callable f) {
    try { io.println(f()); } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
}
any c = E;
any ef = EF;
any ec = EC;
any p = P;
any o = O;
any b = B;
any d = D;
any sub = Sub;
any nc = NC;
show(func(): any { return c(message: "dyn").message; });
show(func(): any { return ef(message: "fielded").message; });
show(func(): any { let e = ec(m: "x", code: 3); return [e.message, e.code]; });
show(func(): any { let e = ec(code: 4); return [e.message, e.code]; });
show(func(): any { let x = p(b: 5, a: "q"); return [x.a, x.b]; });
show(func(): any { let x = p(a: "r"); return [x.a, x.b]; });
show(func(): any { return [o(n: 1).s, o(t: "z").s, o(flag: true, t: "w").s]; });
show(func(): any { return b(v: 7).v; });
show(func(): any { return d(n: 9).n; });
show(func(): any { return sub(a: "inherited").a; });
show(func(): any { return c(...{"message": "dict"}).message; });
show(func(): any { return E(...{"message": "dict direct"}).message; });
show(func(): any { return EF(...{"message": "dict fields"}).message; });
show(func(): any { return E(...["list direct"]).message; });
list<any> classes = [P, E];
show(func(): any { return classes[0](a: "listed").a; });
show(func(): any { return classes[1](message: "listed error").message; });
show(func(): any { return p(zz: 1); });
show(func(): any { return nc(a: 1); });
show(func(): any { return c(msg: "m"); });
show(func(): any { return E(...{"msg": "m"}); });
show(func(): any { return ef(message: "a", other: "b"); });
`
	want := "dyn\n" +
		"fielded\n" +
		"[\"x\", 3]\n" +
		"[\"dm\", 4]\n" +
		"[\"q\", 5]\n" +
		"[\"r\", 2]\n" +
		"[\"int 1\", \"str z false\", \"str w true\"]\n" +
		"7\n" +
		"deco [9, 1]\n10\n" +
		"RuntimeError: Sub constructor expects no arguments\n" +
		"dict\n" +
		"dict direct\n" +
		"dict fields\n" +
		"list direct\n" +
		"listed\n" +
		"listed error\n" +
		"RuntimeError: no matching overload for P\n" +
		"RuntimeError: NC constructor expects no arguments\n" +
		"RuntimeError: E has no parameter msg\n" +
		"RuntimeError: E has no parameter msg\n" +
		"RuntimeError: EF has no parameter other\n"
	ev, vm := parityOutputs(t, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityNamedArgumentsThroughClassValuesAcrossModules(t *testing.T) {
	donor := `module cvndonor;
export class AP { int x; int y; func AP(int x, int y = 0) { this.x = x; this.y = y; } }
export class AE extends Error {}
export class AEC extends Error { int code; func AEC(int code, string m) { parent(m); this.code = code; } }
export func make(any cls): any { return cls(b: 4, a: "made"); }
export func makeError(any cls): any { return cls(message: "made error"); }
`
	main := `import io;
import cvndonor;
class P { string a; int b; func P(string a, int b = 2) { this.a = a; this.b = b; } }
class E extends Error {}
class L extends cvndonor.AE {}
any ap = cvndonor.AP;
io.println([ap(y: 2, x: 1).x, ap(y: 2, x: 1).y]);
any ae = cvndonor.AE;
io.println(ae(message: "imported").message);
any aec = cvndonor.AEC;
io.println([aec(m: "coded", code: 5).message, aec(m: "coded", code: 5).code]);
any l = L;
io.println(l(message: "local child").message);
io.println(cvndonor.make(P).a);
io.println(cvndonor.makeError(E).message);
io.println(cvndonor.makeError(L).message);
`
	want := "[1, 2]\n" +
		"imported\n" +
		"[\"coded\", 5]\n" +
		"local child\n" +
		"made\n" +
		"made error\n" +
		"made error\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"cvndonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
