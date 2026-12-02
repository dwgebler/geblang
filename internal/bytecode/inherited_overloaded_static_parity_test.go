package bytecode_test

import "testing"

func TestInheritedOverloadedStaticOfLocalSubclassOnBothBackends(t *testing.T) {
	modules := map[string]string{"iosdonor.gb": `module iosdonor;
export class Maker {
    static func makeIt(int x): int { return 1; }
    static func makeIt(string x): int { return 2; }
}
export class SubMaker extends Maker {}
`}
	source := `import io;
import reflect;
import iosdonor;
class L extends iosdonor.SubMaker {}
class LL extends L {}
func show(any f): void {
    try { io.println(f()); } catch (Error e) { io.println("${typeof(e)} ${e.message}"); }
}
any kl = L;
any kll = LL;
any t = [1];
for (any v in [1, "s", t]) {
    show(() => L.makeIt(v));
    show(() => kl.makeIt(v));
    show(() => kll.makeIt(v));
    show(() => L.makeIt(x: v));
    show(() => kl.makeIt(x: v));
    show(() => { let f = L.makeIt; return f(v); });
    show(() => reflect.staticMethod(LL, "MAKEIT")(v));
    show(() => reflect.staticMethod(iosdonor.SubMaker, "makeIt")(v));
}
`
	ev, vm := parityModuleOutputs(t, modules, source)
	want := "1\n1\n1\n1\n1\n1\n1\n1\n" +
		"2\n2\n2\n2\n2\n2\n2\n2\n" +
		"RuntimeError no matching overload for L.makeIt\n" +
		"RuntimeError no matching overload for L.makeIt\n" +
		"RuntimeError no matching overload for LL.makeIt\n" +
		"RuntimeError no matching overload for L.makeIt\n" +
		"RuntimeError no matching overload for L.makeIt\n" +
		"RuntimeError no matching overload for L.makeIt\n" +
		"RuntimeError no matching overload for LL.makeIt\n" +
		"RuntimeError no matching overload for SubMaker.makeIt\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}

func TestReflectedOverloadSetUsesDeclaredCaseOnBothBackends(t *testing.T) {
	source := `import io;
import reflect;
class A {
    static func makeIt(int x): int { return 1; }
    static func makeIt(string x): int { return 2; }
    func inst(int x): int { return 1; }
    func inst(string x): int { return 2; }
}
class B extends A {}
try { reflect.staticMethod(B, "MAKEIT")(true); } catch (Error e) { io.println(e.message); }
try { reflect.method(B(), "INST")(true); } catch (Error e) { io.println(e.message); }
`
	ev, vm := parityModuleOutputs(t, map[string]string{}, source)
	want := "no matching overload for B.makeIt\nno matching overload for B.inst\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
