package bytecode_test

import "testing"

const valueOverloadModule = `module far;
import io;
export func f(int a): string { io.print("int "); return "s"; }
export func f(float a): int { io.print("float "); return 1; }
export class Far {
    func k(int a): string { io.print("int "); return "s"; }
    func k(float a): int { io.print("float "); return 1; }
    static func s(int a): string { io.print("int "); return "s"; }
    static func s(float a): int { io.print("float "); return 1; }
}
`

const valueOverloadProgram = `
import far;
import io;
func f(int a): string { io.print("int "); return "s"; }
func f(float a): int { io.print("float "); return 1; }
class O {
    func k(int a): string { io.print("int "); return "s"; }
    func k(float a): int { io.print("float "); return 1; }
    func __invoke(int a): string { io.print("int "); return "s"; }
    func __invoke(float a): int { io.print("float "); return 1; }
    static func s(int a): string { io.print("int "); return "s"; }
    static func s(float a): int { io.print("float "); return 1; }
}
class Child extends O { static func s(bool a): int { return 2; } }
class FarChild extends far.Far { static func s(bool a): int { return 2; } }
class Plain extends far.Far {}
int n = 1; any late = 1;
let K = O; let KC = Child; let KF = FarChild; list<any> classes = [O];
let fv = f; let ffv = far.f; let mv = O().k; let fmv = far.Far().k; let sv = O.s; let csv = FarChild.s; let o = O();
`

func TestExpectedType_ChoosesOverloadsThroughClassesAndValues(t *testing.T) {
	const refused = "int type error: cannot assign string to int"
	statics := []string{"K.s", "KC.s", "KF.s", "classes[0].s", "O.s", "Child.s", "FarChild.s"}
	functions := []string{"f", "far.f", "fv", "ffv", "mv", "fmv", "sv", "csv", "o"}
	literals := []string{"1", "-1", "a: 1", "...[1]", `...{"a": 1}`}
	variables := []string{"n", "a: n", "late", "...[n]"}
	want := map[string]string{}
	for _, callee := range append(statics, functions...) {
		for _, argument := range literals {
			want[callee+"("+argument+")"] = "float 1"
		}
	}
	for _, argument := range variables {
		for _, callee := range statics {
			want[callee+"("+argument+")"] = refused
		}
		for _, callee := range functions {
			want[callee+"("+argument+")"] = "float 1"
		}
	}
	for _, argument := range append(literals, "...[n]") {
		want["Plain.s("+argument+")"] = refused
	}
	for call, output := range want {
		t.Run(call, func(t *testing.T) {
			ev, vm := parityModuleOutputs(t, map[string]string{"far.gb": valueOverloadModule}, valueOverloadProgram+"try { int x = "+call+"; io.println(x); } catch (Error e) { io.println(e.message); }\n")

			if ev != output+"\n" || vm != output+"\n" {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, output)
			}
		})
	}
}

func TestExpectedType_FollowsTheCalleeWhenACallSiteChangesIt(t *testing.T) {
	program := `
import io;
class A { func k(int a): string { return "a"; } func k(float a): int { return 2; } func __invoke(int a): string { return "b"; } func __invoke(float a): int { return 4; } }
class B { func k(int a): int { return 5; } func k(float a): string { return "c"; } func __invoke(int a): int { return 7; } func __invoke(float a): string { return "d"; } }
func f(int a): string { return "e"; } func f(float a): int { return 10; }
func g(int a): int { return 11; } func g(float a): string { return "f"; }
int n = 1;
list<any> callees = [A().k, B().k, A().k, A(), B(), A(), f, g, f, func(int a): int { return 13; }, B(), f];
for (any callee in callees) { int x = callee(n); io.print("${x} "); }
for (any callee in callees) { int x = callee(a: n); io.print("${x} "); }
`
	ev, vm := parityOutputs(t, program)

	const once = "2 5 2 4 7 4 10 11 10 13 7 10 "
	if ev != once+once || vm != once+once {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, once+once)
	}
}

func TestStaticNamedCall_NeverDropsAWrittenName(t *testing.T) {
	const classes = `
import io;
class C {
    static func k(float a, int b = 2): string { return "ab"; }
    static func k(float a, float c = 1.0f): string { return "ac"; }
    static func v(int a, string ...r): string { return "rest"; }
    static func v(any a, int z = 1): string { return "z ${z}"; }
}
class P { static func k(int a, int ...r): string { return "rest"; } }
class D extends P { static func k(float a, float c = 1.0f): string { return "ac"; } }
int i = 3; any n = 1; let K = C;
`
	for call, want := range map[string]string{
		"C.k(c: n, a: n)":              "ac",
		"C.k(b: n, a: n)":              "ab",
		"K.k(c: n, a: n)":              "ac",
		"C.v(z: i, a: i)":              "z 3",
		"D.k(c: n, a: n)":              "ac",
		"D.k(a: n)":                    "rest",
		`D.k(...{"a": n, "c": 1.5f})`:  "rest",
		`D.k(...{"a": i, "other": i})`: "rest",
	} {
		t.Run(call, func(t *testing.T) {
			ev, vm := parityOutputs(t, classes+"io.println("+call+");\n")

			if ev != want+"\n" || vm != want+"\n" {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
			}
		})
	}
}

func TestNamedMethodCall_ExpectedTypeOnlySettlesTies(t *testing.T) {
	const classes = `
import io;
class O {
    static func s(int a): string { io.print("int "); return "s"; }
    static func s(float a): int { io.print("float "); return 1; }
    func k(int a): string { io.print("int "); return "s"; }
    func k(float a): int { io.print("float "); return 1; }
}
class C extends O {
    func up(int n): int { return parent.k(a: n); }
    func late(any n): int { return parent.k(a: n); }
    func literal(): int { return parent.k(a: 1); }
}
int n = 1; any late = 1;
`
	for call, want := range map[string]string{
		"O.s(a: n)":     "int type error: cannot assign string to int",
		"O.s(a: late)":  "int type error: cannot assign string to int",
		"C.s(a: n)":     "int type error: cannot assign string to int",
		"O.s(a: 1)":     "float 1",
		"C().up(n)":     "int C.up expects int return, got string",
		"C().late(n)":   "int C.late expects int return, got string",
		"C().literal()": "float 1",
	} {
		t.Run(call, func(t *testing.T) {
			ev, vm := parityOutputs(t, classes+"try { int x = "+call+"; io.println(x); } catch (Error e) { io.println(e.message); }\n")

			if ev != want+"\n" || vm != want+"\n" {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
			}
		})
	}
}
