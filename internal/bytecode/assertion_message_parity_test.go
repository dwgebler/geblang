package bytecode_test

import "testing"

const assertionMessageProbe = `import io;
import test;

class Probe extends test.Test {
    @test
    func labelled(): void { this.assertEquals(1, 2, "row 3"); }
    @test
    func alike(): void { this.assertEquals(1, "1"); }
    @test
    func nested(): void {
        this.assertEquals({"a": "x".repeat(60), "b": [1, 2]}, {"a": "x".repeat(60), "b": [1, 9]}, "body");
    }
    @test
    func throwsNothing(): void { this.assertThrows(func(): void {}, "", "call"); }
    @test
    func throwsOther(): void {
        this.assertThrowsOf(func(): void { throw ValueError("no"); }, IOError, "", "read");
    }
    @test
    func filledDict(): void { this.assertEmpty({"a": 1}); }
}

for (one in (test.run(Probe)["tests"] as list<any>)) {
    io.println((one as dict<string, any>)["message"]);
}
`

const assertionMessageWant = `AssertionError: row 3: expected 1, got 2
AssertionError: expected 1 (int), got 1 (string)
AssertionError: body: expected {"a": "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx", "b": [1, 2]}, got {"a": "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx", "b": [1, 9]}
  first difference at ["b"][1]: expected 2, got 9
AssertionError: call: expected callable to throw, but it returned normally
AssertionError: read: expected IOError, got ValueError: no
AssertionError: expected empty value, got {"a": 1}
`

func TestAssertionFailures_BothRuntimes_ShowMessageTypesAndFirstDifference(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, assertionMessageProbe)
	if ev != assertionMessageWant || vm != assertionMessageWant {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, assertionMessageWant)
	}
}
