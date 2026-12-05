package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestGeblangTestSysExitFailsTestOnEveryLane(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	fixture := writeTestFixture(t, map[string]string{
		"helper.gb": `module helper;
import sys;
export func bail(int code): void {
    sys.exit(code);
}
`,
		"base.gb": `module base;
import sys;
import test;
export class ExitingBase extends test.Test {
    @test
    func inheritedExit(): void { sys.exit(9); }
}
`,
		"a_test.gb": `import sys;
import test;
import helper;
import base;

class ExitTest extends test.Test {
    @test
    func exits(): void { sys.exit(3); }
    @test
    func exitsZero(): void { sys.exit(0); }
    @test
    func crossModule(): void { helper.bail(4); }
    @test
    func passes(): void { this.assertEquals(1, 1); }
}

class SetupExit extends test.Test {
    func setup(): void { sys.exit(5); }
    @test
    func one(): void { this.assertEquals(1, 1); }
}

class Inherits extends base.ExitingBase {
    @test
    func own(): void { this.assertEquals(1, 1); }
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
		"FAIL ExitTest: exits: called sys.exit(3)",
		"FAIL ExitTest: exitsZero: called sys.exit(0)",
		"FAIL ExitTest: crossModule: called sys.exit(4)",
		"FAIL SetupExit: one: called sys.exit(5)",
		"FAIL Inherits: inheritedExit: called sys.exit(9)",
		"tests: total=8 failed=5 passed=3 skipped=0",
	}
	lanes := map[string][]string{
		"vm":                 {"test", fixture},
		"evaluator":          {"test", "--runtime=evaluator", fixture},
		"parallel":           {"test", "--jobs", "2", fixture},
		"parallel evaluator": {"test", "--jobs", "2", "--runtime=evaluator", fixture},
	}
	for name, args := range lanes {
		t.Run(name, func(t *testing.T) {
			out, err := exec.Command(bin, args...).CombinedOutput()
			if err == nil {
				t.Fatalf("run exited 0:\n%s", out)
			}
			for _, line := range wantLines {
				if !strings.Contains(string(out), line+"\n") {
					t.Fatalf("missing %q in:\n%s", line, out)
				}
			}
		})
	}
}
