package bytecode_test

import "testing"

const errorInheritedCtorClasses = `func tag(any f): any { return func(any ...a): any { io.println("tagged"); return f(...a); }; }
class E1 extends Error { func E1() { io.println("E1()"); } }
class E4 extends E1 {}
class E5 extends E4 { int x = 7; }
class F1 extends Error { int c = 1; }
class F2 extends F1 {}
class EA extends Error { func EA(string m) { io.println("EA(m)"); } }
class EB extends EA {}
class D1 extends RuntimeError { @tag func D1() { io.println("D1()"); parent("from D1"); } }
class D2 extends D1 {}
class W extends Error { func W() { parent("w default"); } }
class W2 extends W {}
func show(any e) {
    try { throw e; } catch (E1 err) {
        io.println("E1 ${typeof(err)} [${err.message}]");
    } catch (Error err) {
        io.println("Error ${typeof(err)} [${err.message}]");
    }
}
`

const errorInheritedCtorSource = `import io;
` + errorInheritedCtorClasses + `
show(E4());
show(E4("m4"));
show(E4(message: "named"));
any e5 = E5();
io.println(e5.x);
show(e5);
any f2 = F2("f");
io.println([f2.c, f2.message]);
show(EB());
show(EB("hi"));
show(D2());
show(W2());
show(W2("override"));
any cls = E4;
show(cls("via value"));
let args = ["spread"];
show(E4(...args));
try { throw E5(); } catch (E1 err) { io.println("thrown ${typeof(err)} ${err.x}"); }
`

const errorInheritedCtorWant = "E1()\nE1 E4 []\n" +
	"E1()\nE1 E4 [m4]\n" +
	"E1()\nE1 E4 [named]\n" +
	"E1()\n7\nE1 E5 []\n" +
	"[1, \"f\"]\n" +
	"Error EB []\n" +
	"Error EB [hi]\n" +
	"tagged\nD1()\nError D2 [from D1]\n" +
	"Error W2 [w default]\n" +
	"Error W2 [override]\n" +
	"E1()\nE1 E4 [via value]\n" +
	"E1()\nE1 E4 [spread]\n" +
	"E1()\nthrown E5 7\n"

func TestParityErrorSubclassRunsInheritedConstructor(t *testing.T) {
	ev, vm := parityOutputs(t, errorInheritedCtorSource)
	if ev != errorInheritedCtorWant || vm != errorInheritedCtorWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, errorInheritedCtorWant)
	}
}

func TestParityErrorSubclassRunsInheritedConstructorAcrossModules(t *testing.T) {
	donor := `module errctordonor;
import io;
export class E1 extends Error { func E1() { io.println("E1()"); } }
export class Mid extends E1 {}
export class Leaf extends Mid { int code = 3; }
export class Plain extends RuntimeError {}
export class WithMsg extends Error { func WithMsg() { parent("default msg"); } }
export class Quiet extends WithMsg {}
`
	main := `import io;
import errctordonor;
func show(any e) {
    try { throw e; } catch (errctordonor.E1 err) {
        io.println("E1 ${typeof(err)} [${err.message}]");
    } catch (Error err) {
        io.println("Error ${typeof(err)} [${err.message}]");
    }
}
show(errctordonor.Mid());
show(errctordonor.Mid("m"));
show(errctordonor.Mid(message: "named"));
any leaf = errctordonor.Leaf();
io.println(leaf.code);
show(leaf);
show(errctordonor.Plain("p"));
show(errctordonor.Plain(message: "pn"));
show(errctordonor.Quiet());
any q = errctordonor.Quiet;
show(q("q"));
`
	ev, vm := parityModuleOutputs(t, map[string]string{"errctordonor.gb": donor}, main)
	want := "E1()\nE1 Mid []\n" +
		"E1()\nE1 Mid [m]\n" +
		"E1()\nE1 Mid [named]\n" +
		"E1()\n3\nE1 Leaf []\n" +
		"Error Plain [p]\n" +
		"Error Plain [pn]\n" +
		"Error Quiet [default msg]\n" +
		"Error Quiet [q]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
