package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestGeblangTestDestructorExitFailsFile(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	fixture := writeTestFixture(t, map[string]string{
		"dtordonor.gb": `module dtordonor;
import sys;
export class Remote {
    func ~Remote() { sys.exit(7); }
}
`,
		"a_test.gb": `import sys;
import test;
class Res {
    func ~Res() { sys.exit(4); }
}
let held = Res();
class DtorExit extends test.Test {
    @test
    func passes(): void { this.assertEquals(1, 1); }
}
`,
		"b_test.gb": `import test;
import dtordonor;
let held = dtordonor.Remote();
class UsesRemote extends test.Test {
    @test
    func passes(): void { this.assertEquals(1, 1); }
}
`,
		"c_test.gb": `import test;
class LaterFile extends test.Test {
    @test
    func runs(): void { this.assertEquals(2, 2); }
}
`,
	})
	wantLines := []string{
		"a_test.gb: destructor for Res called sys.exit(4)",
		"b_test.gb: destructor for Remote called sys.exit(7)",
		"tests: total=5 failed=2 passed=3 skipped=0",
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
