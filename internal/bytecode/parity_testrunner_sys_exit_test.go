package bytecode_test

import "testing"

func TestParityTestRunnerSysExitFailsTest(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import sys;
import test;
class Helper {
    func bail(int code): void { sys.exit(code); }
}
class BodyExit extends test.Test {
    @test
    func three(): void { sys.exit(3); }
    @test
    func zero(): void { sys.exit(0); }
    @test
    func viaMethod(): void { Helper().bail(4); }
    @test
    func inLoop(): void {
        for (i in [1, 2]) {
            if (i == 2) { sys.exit(13); }
        }
    }
    @test
    func inTry(): void {
        try { sys.exit(14); } catch (Error e) { this.fail("caught"); }
    }
    @test
    func inAssertThrows(): void { this.assertThrows(func(): void { sys.exit(17); }); }
    @test
    func inAssertThrowsOf(): void { this.assertThrowsOf(func(): void { sys.exit(18); }, "Error"); }
    @test
    func passes(): void { this.assertEquals(1, 1); }
}
class SetupExit extends test.Test {
    func setup(): void { sys.exit(5); }
    @test
    func one(): void { this.assertEquals(1, 1); }
}
class TeardownExit extends test.Test {
    func teardown(): void { sys.exit(6); }
    @test
    func one(): void { this.assertEquals(1, 1); }
}
class SetupClassExit extends test.Test {
    func setupClass(): void { sys.exit(7); }
    @test
    func one(): void { this.assertEquals(1, 1); }
}
class TeardownClassExit extends test.Test {
    func teardownClass(): void { sys.exit(8); }
    @test
    func one(): void { this.assertEquals(1, 1); }
}
for (cls in [BodyExit, SetupExit, TeardownExit, SetupClassExit, TeardownClassExit]) {
    let r = test.run(cls);
    io.println("${r["total"]} ${r["passed"]} ${r["failed"]}");
    for (f in r["failures"]) { io.println(f); }
}
io.println("run continued");
`)
	want := "8 1 7\n" +
		"three: called sys.exit(3)\n" +
		"zero: called sys.exit(0)\n" +
		"viaMethod: called sys.exit(4)\n" +
		"inLoop: called sys.exit(13)\n" +
		"inTry: called sys.exit(14)\n" +
		"inAssertThrows: called sys.exit(17)\n" +
		"inAssertThrowsOf: called sys.exit(18)\n" +
		"1 0 1\none: called sys.exit(5)\n" +
		"1 0 1\none: teardown: called sys.exit(6)\n" +
		"1 0 1\none: setupClass: called sys.exit(7)\n" +
		"1 0 1\nteardownClass: called sys.exit(8)\n" +
		"run continued\n"
	if ev != want || vm != want {
		t.Fatalf("want:\n%s\nevaluator:\n%s\nvm:\n%s", want, ev, vm)
	}
}
