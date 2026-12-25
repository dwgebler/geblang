package bytecode_test

import "testing"

func TestGeneratorComprehension_KeepsNothingAfterItEnds(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import profile;
func run(int times): int {
    int total = 0;
    for (i in 1..times) {
        let nested = (x * y for x in [1, 2] for y in [3, i] if y > 0);
        for (v in nested) { total += v; }
    }
    return total;
}
func heap(): int { for (i in 1..3) { profile.gc(); } return profile.memStats()["heapAlloc"] as int; }
run(100);
int before = heap();
io.println(run(20000));
int grown = heap() - before;
io.println(grown < 8000000 ? "steady" : "grew ${grown}");
let calls = [];
for (f in (func(): string { return "${x}${y}"; } for x in [1, 2] for y in ["a", "b"])) { calls.push(f); }
for (f in calls) { io.println((f as callable)()); }
`)
	want := "600210000\nsteady\n1a\n1b\n2a\n2b\n"
	if ev != want {
		t.Fatalf("evaluator printed %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm printed %q, want %q", vm, want)
	}
}
