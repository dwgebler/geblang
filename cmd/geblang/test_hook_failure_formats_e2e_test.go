package main

import (
	"os/exec"
	"strings"
	"testing"
)

const hookFailureFixture = `import test;
import hookbase;
class TeardownClassThrows extends test.Test {
    func teardownClass(): void { throw ValueError("tdc"); }
    @test
    func a(): void { this.assertEquals(1, 1); }
    @test
    func b(): void { this.assertEquals(1, 1); }
}
class InheritedTeardownClass extends hookbase.Base {
    @test
    func c(): void { this.assertEquals(1, 1); }
}
class FailedThenTeardownClass extends test.Test {
    func teardownClass(): void { throw ValueError("tdc2"); }
    @test
    func d(): void { this.assertEquals(1, 2); }
}
class SetupClassThrows extends test.Test {
    func setupClass(): void { throw ValueError("sc"); }
    @test
    func e(): void { this.assertEquals(1, 1); }
}
class SetupThrows extends test.Test {
    func setup(): void { throw ValueError("su"); }
    @test
    func f(): void { this.assertEquals(1, 1); }
}
class TeardownThrows extends test.Test {
    func teardown(): void { throw ValueError("td"); }
    @test
    func g(): void { this.assertEquals(1, 1); }
}
`

const hookFailureBase = `module hookbase;
import sys;
import test;
export class Base extends test.Test {
    func teardownClass(): void { sys.exit(3); }
}
`

func TestHookFailuresAgreeAcrossFormats(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	fixture := writeTestFixture(t, map[string]string{"hooks_test.gb": hookFailureFixture, "hookbase.gb": hookFailureBase})
	summary := "tests: total=8 failed=7 passed=1 skipped=0"
	verbose := []string{
		"  PASS a", "  FAIL b: teardownClass: ValueError: tdc",
		"  FAIL c: teardownClass: called sys.exit(3)",
		"  FAIL d: AssertionError: expected 1, got 2", "  FAIL teardownClass: ValueError: tdc2",
		"  FAIL e: setupClass: ValueError: sc", "  FAIL f: ValueError: su", "  FAIL g: teardown: ValueError: td",
	}
	teamcity := []string{
		"testFailed name='b' message='teardownClass: ValueError: tdc'",
		"testFailed name='c' message='teardownClass: called sys.exit(3)'",
		"testFailed name='teardownClass' message='ValueError: tdc2'",
		"testFailed name='e' message='setupClass: ValueError: sc'",
	}
	for _, runtimeFlag := range []string{"--runtime=vm", "--runtime=evaluator"} {
		for _, jobs := range []string{"1", "2"} {
			run := func(format string) string {
				out, _ := exec.Command(bin, "test", runtimeFlag, "--jobs", jobs, "--format", format, fixture).CombinedOutput()
				return string(out)
			}
			for format, want := range map[string][]string{"summary": {summary}, "verbose": append(verbose, summary), "teamcity": append(teamcity, summary)} {
				out := run(format)
				for _, line := range want {
					if !strings.Contains(out, line) {
						t.Fatalf("%s jobs %s %s: missing %q in:\n%s", runtimeFlag, jobs, format, line, out)
					}
				}
				if format == "verbose" && (strings.Count(out, "  PASS ")+strings.Count(out, "  FAIL ") != 8 || strings.Count(out, "  FAIL ") != 7) {
					t.Fatalf("%s jobs %s verbose disagrees with the summary:\n%s", runtimeFlag, jobs, out)
				}
				if format == "teamcity" && (strings.Count(out, "testStarted") != 8 || strings.Count(out, "testFailed") != 7) {
					t.Fatalf("%s jobs %s teamcity disagrees with the summary:\n%s", runtimeFlag, jobs, out)
				}
			}
		}
	}
}
