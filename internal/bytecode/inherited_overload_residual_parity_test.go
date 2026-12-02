package bytecode_test

import "testing"

const receiverLabelSource = `import io;
class Same {
    func amb(int a, any b): string { return "ia"; }
    func amb(any a, int b): string { return "ai"; }
    func one(string s): string { return "s"; }
    func one(bool b): string { return "b"; }
}
class SameChild extends Same {}
class Grand extends SameChild {}
func show(func f): void {
    try { io.println(f()); } catch (Error e) { io.println(e.message); }
}
for (any r in [Same(), SameChild(), Grand()]) {
    show(func(): any { return r.amb(1, 1); });
    show(func(): any { return r.one(1.5f); });
    show(func(): any { return r.one(s: 1.5f); });
    show(func(): any { return r.amb(...[1, 1]); });
}
`

func TestParityInheritedOverloadErrorsNameReceiver(t *testing.T) {
	ev, vm := parityOutputs(t, receiverLabelSource)
	want := ""
	for _, class := range []string{"Same", "SameChild", "Grand"} {
		want += "ambiguous overload for " + class + ".amb\nno matching overload for " + class + ".one\nno matching overload for " + class + ".one\nambiguous overload for " + class + ".amb\n"
	}
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

const residualOverloadDonor = `module ovres;
export class Base {
    func p(float x, int y): string { return "base pfi"; }
    func q(float x, float y): string { return "base qff"; }
    func only(int x): string { return "base only"; }
    func part(int x): string { return "base part int"; }
    func part(string s): string { return "base part s"; }
    func one(string s): string { return "base one s"; }
    func one(bool b): string { return "base one b"; }
}
`

func TestParityCrossModuleInheritedOverloadResiduals(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"ovres.gb": residualOverloadDonor})
	source := `import io;
import ovres;
class Child extends ovres.Base {
    func p(float x, float y): string { return "child pff"; }
    func q(float x, int y): string { return "child qfi"; }
    func only(int x): string { return "child only"; }
    func part(int x): string { return "child part int"; }
}
class Plain extends ovres.Base {}
func show(func f): void {
    try { io.println(f()); } catch (Error e) { io.println(e.message); }
}
any a = Child();
any p = Plain();
Child typed = Child();
any s = "x";
show(func(): any { return a.p(1, 2); });
show(func(): any { return a.q(1, 2); });
show(func(): any { return a.only("x"); });
show(func(): any { return a.only(x: "x"); });
show(func(): any { return typed.only(s); });
show(func(): any { return a.part(true); });
show(func(): any { return a.part("s"); });
show(func(): any { return p.one(1.5f); });
show(func(): any { return p.only(s); });
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "base pfi\nchild qfi\n" +
		"Child.only expects int for parameter 'x', got string\n" +
		"Child.only expects int for parameter 'x', got string\n" +
		"Child.only expects int for parameter 'x', got string\n" +
		"no matching overload for Child.part\nbase part s\n" +
		"no matching overload for Plain.one\n" +
		"Base.only expects int for parameter 'x', got string\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
