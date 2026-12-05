package bytecode_test

import "testing"

func TestParityTestConstructorExitFailsClass(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import sys;
import test;
let built = 0;
class CtorExit extends test.Test {
    func CtorExit() { parent(); sys.exit(5); }
    @test
    func one(): void { this.assertEquals(1, 1); }
    @test
    func two(): void { this.assertEquals(1, 1); }
}
class LaterCtorExit extends test.Test {
    func LaterCtorExit() { parent(); built = built + 1; if (built == 3) { sys.exit(6); } }
    func teardownClass(): void { io.println("teardownClass ran"); }
    @test
    func first(): void { this.assertEquals(1, 1); }
    @test
    func second(): void { this.assertEquals(1, 1); }
}
for (cls in [CtorExit, LaterCtorExit]) {
    let r = test.run(cls);
    io.println("${r["total"]} ${r["passed"]} ${r["failed"]}");
    for (f in r["failures"] as list<any>) { io.println(f); }
}
io.println("continued");
`)
	want := "2 0 2\none: constructor: called sys.exit(5)\ntwo: constructor: called sys.exit(5)\n" +
		"teardownClass ran\n2 1 1\nsecond: constructor: called sys.exit(6)\ncontinued\n"
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output %q, want %q", vm, want)
	}
}
