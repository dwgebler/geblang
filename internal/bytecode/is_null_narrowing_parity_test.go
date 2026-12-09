package bytecode_test

import "testing"

func TestIsNullNarrowing_RunsIdenticallyOnBothBackends(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
func branch(?string x): string {
    if (x is null) { return "none"; } else { return x; }
}
func guard(?string x): string {
    if (x is null || x.isEmpty()) { return "empty"; }
    return x;
}
func pick(?string x): string {
    return (x is not null) ? x : "fallback";
}
io.println([branch("a"), branch(null)]);
io.println([guard("b"), guard(""), guard(null)]);
io.println([pick("c"), pick(null)]);
`)

	want := "[\"a\", \"none\"]\n[\"b\", \"empty\", \"empty\"]\n[\"c\", \"fallback\"]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
