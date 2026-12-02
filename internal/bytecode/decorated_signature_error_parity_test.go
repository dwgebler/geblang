package bytecode_test

import "testing"

func TestDecoratedSignatureErrorNamesMemberOnBothBackends(t *testing.T) {
	source := `import io;
import reflect;
func loose(any f): any { return func(any ... args): any { return "wrapped"; }; }
class C {
    @loose static func one(string label): string { return label; }
    @loose func two(string label): string { return label; }
    @loose func ov(string label): string { return label; }
    @loose func ov(bool label, int n): string { return "b"; }
}
enum E { A; @loose func em(string label): string { return label; } }
@loose func top(string label): string { return label; }
any x = 1;
func t(string what, func f): void {
    try { f(); io.println("${what}: ok"); } catch (Error e) { io.println("${what}: ${e.message}"); }
}
t("static", func(): void { C.one(x); });
t("method", func(): void { C().two(x); });
t("overload", func(): void { C().ov(x); });
t("enum", func(): void { E.A.em(x); });
t("top", func(): void { top(x); });
t("method value", func(): void { let m = C().two; m(x); });
t("static value", func(): void { let m = C.one; m(x); });
t("reflect.method", func(): void { reflect.method(C(), "two")(x); });
t("reflect unbound", func(): void { reflect.method(C, "two")(C(), x); });
t("reflect.staticMethod", func(): void { reflect.staticMethod(C, "one")(x); });
t("reflect.function", func(): void { reflect.function("top")(x); });
t("enum value", func(): void { let m = E.A.em; m(x); });
t("reflect enum", func(): void { reflect.method(E.A, "em")(x); });
t("named", func(): void { C().two(label: x); });
`
	want := "static: C.one expects string for parameter 'label', got int\nmethod: C.two expects string for parameter 'label', got int\noverload: no matching overload for C.ov\nenum: E.em expects string for parameter 'label', got int\ntop: top expects string for parameter 'label', got int\nmethod value: C.two expects string for parameter 'label', got int\nstatic value: C.one expects string for parameter 'label', got int\nreflect.method: C.two expects string for parameter 'label', got int\nreflect unbound: C.two expects string for parameter 'label', got int\nreflect.staticMethod: C.one expects string for parameter 'label', got int\nreflect.function: top expects string for parameter 'label', got int\nenum value: E.em expects string for parameter 'label', got int\nreflect enum: E.em expects string for parameter 'label', got int\nnamed: C.two expects string for parameter 'label', got int\n"
	ev, vm := parityOutputs(t, source)
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}

func TestDecoratedSignatureErrorNamesMemberCrossModuleOnBothBackends(t *testing.T) {
	modules := map[string]string{"d3donor.gb": `module d3donor;
export func loose(any f): any { return func(any ... args): any { return "wrapped"; }; }
export class Box {
    @loose static func one(string label): string { return label; }
    @loose func two(string label): string { return label; }
    @loose async func three(string label): string { return label; }
}
export enum Tone { Low; @loose func em(string label): string { return label; } }
@loose export func top(string label): string { return label; }
`}
	source := `import io;
import reflect;
import d3donor;
from d3donor import loose, top, Box;
class Kid extends Box {}
class Local {
    @loose func two(string label): string { return label; }
    @loose async func three(string label): string { return label; }
    @loose func arity(string label, int n): string { return label; }
}
@loose func localTop(string label): string { return label; }
any x = 1;
func t(string what, func f): void {
    try { f(); io.println("${what}: ok"); } catch (Error e) { io.println("${what}: ${e.message}"); }
}
t("imported static", func(): void { Box.one(x); });
t("imported method", func(): void { Box().two(x); });
t("kid method", func(): void { Kid().two(x); });
t("kid static", func(): void { Kid.one(x); });
t("imported async", func(): void { await Box().three(x); });
t("imported enum", func(): void { d3donor.Tone.Low.em(x); });
t("imported top", func(): void { top(x); });
t("qualified top", func(): void { d3donor.top(x); });
t("local imported decorator", func(): void { Local().two(x); });
t("local async", func(): void { await Local().three(x); });
t("local top", func(): void { localTop(x); });
t("arity many", func(): void { any l = Local(); l.arity("a", 1, 2); });
t("arity missing", func(): void { any l = Local(); l.arity("a"); });
t("method value", func(): void { let m = Kid().two; m(x); });
t("reflect.method", func(): void { reflect.method(Kid(), "two")(x); });
t("reflect.staticMethod", func(): void { reflect.staticMethod(Kid, "one")(x); });
t("reflect.function", func(): void { reflect.function("top")(x); });
`
	want := "imported static: Box.one expects string for parameter 'label', got int\nimported method: Box.two expects string for parameter 'label', got int\nkid method: Box.two expects string for parameter 'label', got int\nkid static: Box.one expects string for parameter 'label', got int\nimported async: Box.three expects string for parameter 'label', got int\nimported enum: Tone.em expects string for parameter 'label', got int\nimported top: top expects string for parameter 'label', got int\nqualified top: top expects string for parameter 'label', got int\nlocal imported decorator: Local.two expects string for parameter 'label', got int\nlocal async: Local.three expects string for parameter 'label', got int\nlocal top: localTop expects string for parameter 'label', got int\narity many: no matching overload for Local.arity\narity missing: no matching overload for Local.arity\nmethod value: Box.two expects string for parameter 'label', got int\nreflect.method: Box.two expects string for parameter 'label', got int\nreflect.staticMethod: Box.one expects string for parameter 'label', got int\nreflect.function: top expects string for parameter 'label', got int\n"
	ev, vm := parityModuleOutputs(t, modules, source)
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
