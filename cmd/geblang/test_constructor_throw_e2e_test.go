package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestGeblangTestFailuresDoNotEndTheRun(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	fixture := writeTestFixture(t, map[string]string{
		"ctorbase.gb": `module ctorbase;
import test;
export class ThrowingBase extends test.Test {
    func ThrowingBase() { parent(); throw ValueError("base ctor"); }
}
`,
		"a_test.gb": `import io;
import test;
import ctorbase;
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
    @test
    func first(): void { this.assertEquals(1, 1); }
    @test
    func second(): void { this.assertEquals(1, 1); }
}
class InheritsThrow extends ctorbase.ThrowingBase {
    @test
    func own(): void { this.assertEquals(1, 1); }
}
class SetupClassThrows extends test.Test {
    func setupClass(): void { throw ValueError("setup class"); }
    @test
    func a(): void { this.assertEquals(1, 1); }
}
class TeardownClassThrows extends test.Test {
    func teardownClass(): void { throw ValueError("teardown class"); }
    @test
    func b(): void { this.assertEquals(1, 1); }
}
class SameFile extends test.Test {
    @test
    func runs(): void { this.assertEquals(1, 1); }
}
`,
		"b_test.gb": `import test;
class Broken extends test.Test {
    @test
    func x(): void { let = ; }
}
`,
		"c_test.gb": `import test;
import no_such_module_here;
class Imp extends test.Test {
    @test
    func y(): void { this.assertEquals(1, 1); }
}
`,
		"d_test.gb": `import test;
throw ValueError("top level boom");
class Top extends test.Test {
    @test
    func z(): void { this.assertEquals(1, 1); }
}
`,
		"e_test.gb": `import test;
class LaterFile extends test.Test {
    @test
    func runs(): void { this.assertEquals(2, 2); }
}
`,
	})
	wantLines := []string{
		"FAIL CtorThrow: one: constructor: ValueError: class ctor",
		"FAIL CtorThrow: two: constructor: ValueError: class ctor",
		"FAIL LaterCtorThrow: second: constructor: ValueError: third",
		"FAIL InheritsThrow: own: constructor: ValueError: base ctor",
		"FAIL SetupClassThrows: a: setupClass: ValueError: setup class",
		"FAIL TeardownClassThrows: teardownClass: ValueError: teardown class",
		"expected expression, got =",
		"cannot resolve import no_such_module_here: cannot resolve module \"no_such_module_here\"",
		"d_test.gb: uncaught ValueError: top level boom",
		"tests: total=12 failed=9 passed=3 skipped=0",
	}
	lanes := [][]string{
		{"test", fixture},
		{"test", "--runtime=evaluator", fixture},
		{"test", "--jobs", "2", fixture},
		{"test", "--jobs", "2", "--runtime=evaluator", fixture},
	}
	for _, args := range lanes {
		out, err := exec.Command(bin, args...).CombinedOutput()
		if err == nil {
			t.Fatalf("%v exited 0:\n%s", args, out)
		}
		for _, line := range wantLines {
			if !strings.Contains(string(out), line+"\n") {
				t.Fatalf("%v: missing %q in:\n%s", args, line, out)
			}
		}
		if strings.Contains(string(out), "ran\n") {
			t.Fatalf("%v: a class hook ran after its constructor threw:\n%s", args, out)
		}
	}
}
