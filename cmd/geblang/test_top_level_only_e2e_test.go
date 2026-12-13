package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestTestFileWithoutClassesRunsTopLevelCode(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	fixture := writeTestFixture(t, map[string]string{
		"throws_test.gb":   "import io;\nio.println(\"top\");\nthrow ValueError(\"top level boom\");\n",
		"exits_test.gb":    "import sys;\nsys.exit(3);\n",
		"faults_test.gb":   "import topdonor;\nint zero = 0;\nint n = topdonor.half(1 // zero);\n",
		"clean_test.gb":    "import topdonor;\nassert(topdonor.half(4) == 2);\n",
		"filtered_test.gb": "import test;\nthrow ValueError(\"filtered\");\nclass Other extends test.Test {\n    @test\n    func x(): void { this.assertTrue(true); }\n}\n",
		"topdonor.gb":      "module topdonor;\nexport func half(int n): int { return n // 2; }\n",
	})
	want := []string{
		"throws_test.gb: uncaught ValueError: top level boom\n  at <top level> (line 3)\n",
		"exits_test.gb: test runner exited with 3\n",
		"faults_test.gb: uncaught RuntimeError: integer division by zero\n  at <top level> (line 3)\n",
		"filtered_test.gb: uncaught ValueError: filtered\n",
		"tests: total=4 failed=4 passed=0 skipped=0\n",
	}
	for _, runtimeFlag := range []string{"--runtime=vm", "--runtime=evaluator"} {
		for _, jobs := range []string{"1", "2"} {
			for _, format := range []string{"summary", "verbose", "teamcity"} {
				args := []string{"test", runtimeFlag, "--jobs", jobs, "--format", format, "--tag", "none", fixture}
				out, err := exec.Command(bin, args...).CombinedOutput()
				if _, ok := err.(*exec.ExitError); !ok {
					t.Fatalf("%v: want a failing exit, got %v:\n%s", args, err, out)
				}
				text := string(out)
				if format == "teamcity" {
					text = strings.ReplaceAll(text, "##teamcity[message text='tests: total=4 failed=4 passed=0 skipped=0' status='NORMAL']", "tests: total=4 failed=4 passed=0 skipped=0")
				}
				for _, line := range want {
					if !strings.Contains(text, line) {
						t.Fatalf("%v: missing %q in:\n%s", args, line, out)
					}
				}
				if strings.Contains(text, "clean_test.gb") {
					t.Fatalf("%v: clean file reported:\n%s", args, out)
				}
			}
		}
	}
	out, err := exec.Command(bin, "test", "--class", "Missing", fixture).CombinedOutput()
	exit, isExit := err.(*exec.ExitError)
	if !isExit || exit.ExitCode() != 1 || strings.Contains(string(out), "_test.gb:") || !strings.Contains(string(out), "no tests matched the filters") {
		t.Fatalf("a class filter must skip files without a matching class and report the empty selection, got %v:\n%s", err, out)
	}
}
