package bytecode_test

import "testing"

func TestCallArityOrder_MissingArgumentReportedBeforeArgumentType(t *testing.T) {
	source := `import io;
func labelled(string label, int v): int { return v; }
class A {
    @labelled int x;
    @labelled static int s;
    func m(string a, int b): int { return b; }
}
class B extends A {}
func show(string tag, any f): void {
    try { f(); } catch (Error e) { io.println(tag + ": " + e.class + ": " + e.message); }
}
any fn = labelled;
any lam = func(string a, int b): int { return b; };
any arrow = (string a, int b) => b;
show("field", () => { B().x = 5; });
show("static", () => { B.s = 5; });
show("function", () => fn(5));
show("lambda", () => lam(5));
show("arrow", () => arrow(5));
show("bound", () => { any m = B().m; return m(5); });
show("type only", () => fn(5, 6));
`

	ev, vm := parityOutputs(t, source)

	want := `field: RuntimeError: labelled missing argument v
static: RuntimeError: labelled missing argument v
function: RuntimeError: labelled missing argument v
lambda: RuntimeError: <closure> missing argument b
arrow: RuntimeError: <closure> missing argument b
bound: RuntimeError: A.m missing argument b
type only: TypeError: labelled expects string for parameter 'label', got int
`
	if ev != want {
		t.Fatalf("evaluator:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want)
	}
}
