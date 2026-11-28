package bytecode_test

import "testing"

func TestParityTestMethodsRunOnFreshInstances(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import test;
class Probe extends test.Test {
    int seen = 0;
    @test
    func first(): void { this.seen = this.seen + 1; io.println("first ${this.seen}"); }
    @test
    func second(): void { this.seen = this.seen + 1; io.println("second ${this.seen}"); }
}
let result = test.run(Probe);
io.println(result["passed"]);
`)
	want := "first 1\nsecond 1\n2\n"
	if ev != want || vm != want {
		t.Fatalf("test isolation:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
