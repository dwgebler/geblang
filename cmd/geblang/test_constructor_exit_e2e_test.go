package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestGeblangTestConstructorExitFailsClass(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	fixture := writeTestFixture(t, map[string]string{
		"ctorbase.gb": `module ctorbase;
import sys;
import test;
export class ExitingBase extends test.Test {
    func ExitingBase() { parent(); sys.exit(9); }
}
`,
		"a_test.gb": `import sys;
import test;
import ctorbase;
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
    @test
    func first(): void { this.assertEquals(1, 1); }
    @test
    func second(): void { this.assertEquals(1, 1); }
}
class InheritsExit extends ctorbase.ExitingBase {
    @test
    func own(): void { this.assertEquals(1, 1); }
}
class SameFile extends test.Test {
    @test
    func runs(): void { this.assertEquals(1, 1); }
}
`,
		"b_test.gb": `import test;
class LaterFile extends test.Test {
    @test
    func runs(): void { this.assertEquals(2, 2); }
}
`,
	})
	wantLines := []string{
		"FAIL CtorExit: one: constructor: called sys.exit(5)",
		"FAIL CtorExit: two: constructor: called sys.exit(5)",
		"FAIL LaterCtorExit: second: constructor: called sys.exit(6)",
		"FAIL InheritsExit: own: constructor: called sys.exit(9)",
		"tests: total=7 failed=4 passed=3 skipped=0",
	}
	lanes := [][]string{
		{"test", fixture},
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
	}
}
