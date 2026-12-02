package bytecode_test

import (
	"strings"
	"testing"
)

func TestParityTestAssertionsThrowAssertionError(t *testing.T) {
	src := `import io;
import test;
class T extends test.Test {
    @test
    func notSwallowedByRuntimeError(): void {
        try {
            this.fail("boom");
        } catch (RuntimeError e) {
            io.println("swallowed");
        }
    }
    @test
    func catchableAsAssertionError(): void {
        let seen = [];
        try { this.assertEquals(1, 2); } catch (AssertionError e) { seen.push(e.message); }
        try { this.assertTrue(false); } catch (Error e) { seen.push((e instanceof RuntimeError) as string); }
        try { this.assertContains([1], 2); } catch (AssertionError e) { seen.push(e.message); }
        try { this.assertThrows(func(): void {}); } catch (AssertionError e) { seen.push(e.message); }
        io.println(seen);
    }
    @test
    func throwsOfDistinguishesClasses(): void {
        this.assertThrowsOf(func(): void { this.fail("x"); }, "AssertionError");
        this.assertThrowsOf(func(): void { this.fail("x"); }, "Error");
        this.assertThrowsOf(func(): void { this.fail("x"); }, "RuntimeError");
    }
    @test
    func usageErrorStaysRuntimeError(): void {
        this.assertThrowsOf(func(): void { this.fail("a", "b"); }, "RuntimeError");
    }
}
let result = test.run(T);
for (f in result["failures"]) { io.println(f); }
io.println(result["passed"]);
`
	ev, vm := parityOutputsStdlib(t, src)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	for _, want := range []string{
		"[\"expected 1, got 2\", \"false\", \"expected [1] to contain 2\", \"expected callable to throw, but it returned normally\"]",
		"notSwallowedByRuntimeError: AssertionError: boom",
		"throwsOfDistinguishesClasses: AssertionError: expected RuntimeError, got AssertionError: x",
	} {
		if !strings.Contains(ev, want) {
			t.Fatalf("missing %q in output:\n%s", want, ev)
		}
	}
	if !strings.HasSuffix(ev, "\n2\n") {
		t.Fatalf("want 2 passing tests:\n%s", ev)
	}
	if strings.Contains(ev, "swallowed") {
		t.Fatalf("catch (RuntimeError) swallowed an assertion:\n%s", ev)
	}
}
