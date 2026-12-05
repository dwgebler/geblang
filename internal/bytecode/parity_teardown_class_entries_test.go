package bytecode_test

import "testing"

func TestParityTeardownClassFailureMatchesTestEntries(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import test;
class Passing extends test.Test {
    func teardownClass(): void { throw ValueError("tdc"); }
    @test
    func a(): void { this.assertEquals(1, 1); }
    @test
    func b(): void { this.assertEquals(1, 1); }
}
class Failing extends test.Test {
    func teardownClass(): void { throw ValueError("tdc2"); }
    @test
    func c(): void { this.assertEquals(1, 2); }
}
class Empty extends test.Test {
    func teardownClass(): void { throw ValueError("tdc3"); }
}
for (cls in [Passing, Failing, Empty]) {
    let r = test.run(cls);
    io.println("${r["total"]} ${r["passed"]} ${r["failed"]} ${r["tests"].length()}");
    for (entry in r["tests"]) {
        io.println("${entry["name"]} ${entry["passed"]} ${entry["message"] ?? ""}");
    }
}
`)
	want := "2 1 1 2\na true \nb false teardownClass: ValueError: tdc\n" +
		"2 0 2 2\nc false AssertionError: expected 1, got 2\nteardownClass false ValueError: tdc2\n" +
		"1 0 1 1\nteardownClass false ValueError: tdc3\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}
