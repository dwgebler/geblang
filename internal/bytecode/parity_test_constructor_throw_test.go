package bytecode_test

import "testing"

func TestParityTestConstructorThrowFailsClass(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import test;
let built = 0;
class CtorThrow extends test.Test {
    func CtorThrow() { parent(); throw ValueError("class ctor"); }
    func setupClass(): void { io.println("setupClass ran"); }
    func teardownClass(): void { io.println("teardownClass ran"); }
    @test
    func one(): void { this.assertEquals(1, 1); }
    @test
    func two(): void { this.assertEquals(1, 1); }
}
class LaterCtorThrow extends test.Test {
    func LaterCtorThrow() { parent(); built = built + 1; if (built == 3) { throw ValueError("third"); } }
    func teardownClass(): void { io.println("teardownClass ran"); }
    @test
    func first(): void { this.assertEquals(1, 1); }
    @test
    func second(): void { this.assertEquals(1, 1); }
}
for (cls in [CtorThrow, LaterCtorThrow]) {
    let r = test.run(cls);
    io.println("${r["total"]} ${r["passed"]} ${r["failed"]}");
    for (f in r["failures"] as list<any>) { io.println((f as string).split("\n")[0]); }
}
io.println("continued");
`)
	want := "2 0 2\none: constructor: ValueError: class ctor\ntwo: constructor: ValueError: class ctor\n" +
		"teardownClass ran\n2 1 1\nsecond: constructor: ValueError: third\ncontinued\n"
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output %q, want %q", vm, want)
	}
}
