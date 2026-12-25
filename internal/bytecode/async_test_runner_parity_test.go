package bytecode_test

import "testing"

const asyncTestRunnerReport = `
for (cls in classes) {
    let r = test.run(cls);
    io.println("${r["total"]} ${r["passed"]} ${r["failed"]} ${r["skipped"]}");
    for (entry in r["tests"]) {
        io.println("${entry["name"]} ${entry["passed"]} ${entry["message"] ?? ""}");
    }
}
`

func TestParityTestRunnerWaitsForAsyncTestMethods(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import test;
import async;
async func later(int n): int { await async.sleep(1); return n; }
class Base extends test.Test {
    @test
    async func inheritedFails(): void { await async.sleep(1); this.assertTrue(false); }
}
class Bodies extends Base {
    @test
    async func passes(): void { this.assertEquals(2, await later(2)); }
    @test
    async func failsAnAssertion(): void { await async.sleep(1); this.assertEquals(1, 2); }
    @test
    async func throws(): void { await async.sleep(1); throw RuntimeError("boom"); }
    @test
    func returnsAFailingTask(): any { return this.throws(); }
    @test
    async func skips(): void { await async.sleep(1); this.skip("not today"); }
}
let classes = [Bodies];
`+asyncTestRunnerReport)
	want := "6 1 4 1\n" +
		"passes true \n" +
		"failsAnAssertion false AssertionError: expected 1, got 2\n" +
		"throws false RuntimeError: boom\n" +
		"returnsAFailingTask false RuntimeError: boom\n" +
		"skips false not today\n" +
		"inheritedFails false AssertionError: expected true\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestParityTestRunnerWaitsForAsyncHooks(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import test;
import async;
class Ready extends test.Test {
    bool ready = false;
    async func setup(): void { await async.sleep(3); this.ready = true; }
    @test
    func setupFinishedFirst(): void { this.assertTrue(this.ready); }
}
class SetupThrows extends test.Test {
    async func setup(): void { await async.sleep(1); throw ValueError("su"); }
    @test
    func a(): void { this.assertTrue(true); }
}
class TeardownThrows extends test.Test {
    async func teardown(): void { await async.sleep(1); throw ValueError("td"); }
    @test
    func b(): void { this.assertTrue(true); }
}
class SetupClassThrows extends test.Test {
    async func setupClass(): void { await async.sleep(1); throw ValueError("sc"); }
    @test
    func c(): void { this.assertTrue(true); }
}
class TeardownClassThrows extends test.Test {
    async func teardownClass(): void { await async.sleep(1); throw ValueError("tdc"); }
    @test
    func d(): void { this.assertTrue(true); }
}
class HookBase extends test.Test {
    async func setup(): void { await async.sleep(1); throw ValueError("inherited su"); }
}
class InheritedHook extends HookBase {
    @test
    func e(): void { this.assertTrue(true); }
}
let classes = [Ready, SetupThrows, TeardownThrows, SetupClassThrows, TeardownClassThrows, InheritedHook];
`+asyncTestRunnerReport)
	want := "1 1 0 0\nsetupFinishedFirst true \n" +
		"1 0 1 0\na false ValueError: su\n" +
		"1 0 1 0\nb false teardown: ValueError: td\n" +
		"1 0 1 0\nc false setupClass: ValueError: sc\n" +
		"1 0 1 0\nd false teardownClass: ValueError: tdc\n" +
		"1 0 1 0\ne false ValueError: inherited su\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestParityAssertThrowsWaitsForAnAsyncCallable(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import test;
import async;
async func boom(): void { await async.sleep(1); throw ValueError("boom"); }
async func fine(): int { await async.sleep(1); return 1; }
func plainReturningTask(): any { return boom(); }
class Thrower {
    async func go(): void { await async.sleep(1); throw TypeError("method"); }
    static async func make(): void { await async.sleep(1); throw TypeError("static"); }
}
class Throws extends test.Test {
    @test
    func seesAnAsyncFailure(): void { this.assertThrows(boom); }
    @test
    func seesTheMessage(): void { this.assertThrows(boom, "boom"); }
    @test
    func seesAnAsyncLambda(): void {
        this.assertThrows(async func(): void { await async.sleep(1); throw ValueError("x"); });
    }
    @test
    func seesATaskFromAPlainFunction(): void { this.assertThrows(plainReturningTask, "boom"); }
    @test
    func seesAMethodAndAStatic(): void {
        this.assertThrowsOf(Thrower().go, TypeError, "method");
        this.assertThrowsOf(Thrower.make, "TypeError", "static");
    }
    @test
    func classOfAnAsyncFailure(): void { this.assertThrowsOf(boom, ValueError); }
    @test
    func wrongClassIsReported(): void { this.assertThrowsOf(boom, TypeError); }
    @test
    func asyncThatReturnsIsReported(): void { this.assertThrows(fine); }
    @test
    func asyncThatReturnsIsReportedByClass(): void { this.assertThrowsOf(fine, ValueError); }
}
let classes = [Throws];
`+asyncTestRunnerReport)
	want := "9 6 3 0\n" +
		"seesAnAsyncFailure true \n" +
		"seesTheMessage true \n" +
		"seesAnAsyncLambda true \n" +
		"seesATaskFromAPlainFunction true \n" +
		"seesAMethodAndAStatic true \n" +
		"classOfAnAsyncFailure true \n" +
		"wrongClassIsReported false AssertionError: expected TypeError, got ValueError: boom\n" +
		"asyncThatReturnsIsReported false AssertionError: expected callable to throw, but it returned normally\n" +
		"asyncThatReturnsIsReportedByClass false AssertionError: expected callable to throw ValueError, but it returned normally\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestParityAsyncTestFailureTraceNamesTheTestAndItsCaller(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import test;
import async;
class Traced extends test.Test {
    func helper(): void { throw ValueError("deep"); }
    @test
    async func nested(): void {
        await async.sleep(1);
        this.helper();
    }
    @test
    async func fault(): void {
        await async.sleep(1);
        list<int> xs = [];
        io.println(xs[3]);
    }
}
for (failure in test.run(Traced)["failures"]) {
    io.println(failure);
}
`)
	want := "nested: ValueError: deep\n  at Traced.helper (line 5)\n  at Traced.nested (line 9)\n  at <top level> (line 18)\n" +
		"fault: ValueError: list index out of range\n  at Traced.fault (line 15)\n  at <top level> (line 18)\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}
