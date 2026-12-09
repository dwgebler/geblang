package bytecode_test

import "testing"

func TestTernaryNarrowing_RunsIdenticallyOnBothBackends(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
class Box { string s = ""; }
func declared(?string x): string {
    string b = (x != null && !x.isEmpty()) ? x : "/fallback";
    return b;
}
func reassigned(?string x): string {
    string b = "start";
    b = (x == null) ? "/fallback" : x;
    return b;
}
func viaField(?string x): string {
    Box box = Box();
    box.s = (x == null || x.isEmpty()) ? "/fallback" : x;
    return box.s;
}
func nested(?string x, ?string y): string {
    return (x != null) ? ((y != null) ? y : x) : "/none";
}
func typed(any v): string {
    return (v instanceof string) ? v : "not a string";
}
io.println([declared("/cache"), declared(""), declared(null)]);
io.println([reassigned("/r"), reassigned(null)]);
io.println([viaField("/f"), viaField(""), viaField(null)]);
io.println([nested("x", "y"), nested("x", null), nested(null, "y")]);
io.println([typed("s"), typed(3)]);
`)

	want := "[\"/cache\", \"/fallback\", \"/fallback\"]\n[\"/r\", \"/fallback\"]\n[\"/f\", \"/fallback\", \"/fallback\"]\n[\"y\", \"x\", \"/none\"]\n[\"s\", \"not a string\"]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
