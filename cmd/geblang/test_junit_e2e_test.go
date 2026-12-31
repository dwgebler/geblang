package main

import (
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"geblang/internal/native"
)

const junitFixture = `import io;
import test;
class Rows extends test.Test {
    func rows(): dict<string, any> { return {"a<b": 1, "two": 2}; }
    @test
    @cases("rows")
    func one(int n): void { this.assertEquals(1, n, "bell \u{7} & \"quote\""); }
    @test
    func throws(): void { throw ValueError("bad"); }
    @test
    func skips(): void { this.skip("later"); }
    @test
    func prints(): void { io.print("</testsuites> no newline"); }
}
`

func readJUnit(t *testing.T, path string) junitSuites {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var report junitSuites
	if err := xml.Unmarshal(data, &report); err != nil {
		t.Fatalf("%v in:\n%s", err, data)
	}
	return report
}

func TestJUnit_EveryOutcome_IsWrittenOnBothRuntimes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := writeTestFixture(t, map[string]string{"rows_test.gb": junitFixture, "broken_test.gb": "import test;\nclass {"})
	if err := os.Rename(files, filepath.Join(dir, "tests")); err != nil {
		t.Fatal(err)
	}

	for _, runtimeFlag := range []string{"--runtime=vm", "--runtime=evaluator"} {
		for _, jobs := range []string{"1", "2"} {
			path := "out/" + strings.TrimPrefix(runtimeFlag, "--runtime=") + jobs + ".xml"
			cmd := exec.Command(bin, "test", runtimeFlag, "--jobs", jobs, "--junit", path, "tests")
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "tests: total=6 failed=3 passed=2 skipped=1") {
				t.Fatalf("%s jobs %s: %v\n%s", runtimeFlag, jobs, err, out)
			}

			report := readJUnit(t, filepath.Join(dir, path))

			if report.Tests != 6 || report.Failures != 1 || report.Errors != 2 || report.Skipped != 1 || len(report.Suites) != 2 {
				t.Fatalf("%s jobs %s: totals %+v", runtimeFlag, jobs, report)
			}
			broken, rows := report.Suites[0].Cases[0], report.Suites[1]
			if broken.Error == nil || broken.ClassName != "tests.broken_test" || rows.File != "tests/rows_test.gb" {
				t.Fatalf("%s jobs %s: suites %+v", runtimeFlag, jobs, report.Suites)
			}
			names := []string{}
			for _, test := range rows.Cases {
				names = append(names, test.ClassName+" "+test.Name)
			}
			if got := strings.Join(names, ","); got != "tests.rows_test.Rows one[a<b],tests.rows_test.Rows one[two],tests.rows_test.Rows throws,tests.rows_test.Rows skips,tests.rows_test.Rows prints" {
				t.Fatalf("%s jobs %s: names %s", runtimeFlag, jobs, got)
			}
			failure := rows.Cases[1].Failure
			if failure == nil || failure.Type != "AssertionError" || !strings.Contains(failure.Message, `& "quote": expected 1, got 2`) || !strings.Contains(failure.Text, "at Rows.one") {
				t.Fatalf("%s jobs %s: failure %+v", runtimeFlag, jobs, failure)
			}
			if rows.Cases[2].Error == nil || rows.Cases[3].Skipped == nil || rows.Cases[3].Skipped.Message != "later" {
				t.Fatalf("%s jobs %s: cases %+v", runtimeFlag, jobs, rows.Cases)
			}
		}
	}
}

func TestJUnit_LimitEndsTheRun_NamesTheFileThatWasRunning(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := writeTestFixture(t, map[string]string{
		"a_test.gb": "import test;\nclass A extends test.Test {\n    @test\n    func ok(): void {}\n}\n",
		"b_test.gb": "import test;\nclass B extends test.Test {\n    @test\n    func hangs(): void { while (true) {} }\n}\n",
	})
	for _, jobs := range []string{"1", "2"} {
		path := filepath.Join(dir, jobs+".xml")

		out, err := exec.Command(bin, "test", "--max-time", "4s", "--jobs", jobs, "--junit", path, dir).CombinedOutput()

		if err == nil {
			t.Fatalf("jobs %s: want a failure:\n%s", jobs, out)
		}
		report := readJUnit(t, path)
		if report.Tests != 2 || report.Errors != 1 || report.Suites[0].Name != "A" || !strings.HasSuffix(report.Suites[1].File, "b_test.gb") {
			t.Fatalf("jobs %s: report %+v", jobs, report)
		}
	}
}

func TestJUnit_AssertionsOutsideTheTestBody_AreFailures(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	class := func(name, hooks string) string {
		return "class " + name + " extends test.Test {\n" + hooks + "\n    @test\n    func ok(): void {}\n}\n"
	}
	fails := "this.assertTrue(false, \"left open\"); }"
	dir := writeTestFixture(t, map[string]string{"h_test.gb": "import test;\n" +
		class("Teardown", "    func teardown(): void { "+fails) +
		class("TeardownClass", "    func teardownClass(): void { "+fails) +
		class("SetupClass", "    func setupClass(): void { "+fails) +
		class("Thrown", "    func teardown(): void { throw ValueError(\"AssertionError: no\"); }") +
		"class Table extends test.Test {\n    func rows(): list<any> { this.assertTrue(false); return []; }\n    @test\n    @cases(\"rows\")\n    func ok(int a): void {}\n}\n"})
	for _, args := range [][]string{{"--runtime=vm"}, {"--runtime=evaluator"}, {"--runtime=vm", "--jobs", "2"}} {
		path := filepath.Join(dir, "out.xml")

		out, _ := exec.Command(bin, append(append([]string{"test"}, args...), "--junit", path, dir)...).CombinedOutput()

		report := readJUnit(t, path)
		if report.Tests != 5 || report.Failures != 4 || report.Errors != 1 {
			t.Fatalf("%v: %+v\n%s", args, report, out)
		}
		for _, suite := range report.Suites {
			if (suite.Cases[0].Failure != nil) != (suite.Name != "Thrown") {
				t.Fatalf("%v: %s %+v", args, suite.Name, suite.Cases[0])
			}
		}
	}
}

func TestJUnit_UnusablePath_IsAUsageError(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := writeTestFixture(t, map[string]string{"a_test.gb": "import test;\n"})
	for _, args := range [][]string{{"--junit"}, {"--junit="}, {"--junit", dir, dir}} {
		out, err := exec.Command(bin, append([]string{"test"}, args...)...).CombinedOutput()
		if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 2 || !strings.Contains(string(out), "--junit") {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
}

func TestTestRunner_OutputWithoutFinalNewline_KeepsTheResults(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := writeTestFixture(t, map[string]string{"p_test.gb": "import io;\nimport test;\nclass P extends test.Test {\n    @test\n    func prints(): void { io.print(\"no newline\"); }\n    @test\n    func captures(): void { io.captureStdout(); }\n}\n"})
	for _, runtimeFlag := range []string{"--runtime=vm", "--runtime=evaluator"} {
		for format, want := range map[string]string{
			"summary":  "no newline\ntests: total=2 failed=0 passed=2 skipped=0\n",
			"verbose":  "no newline\nP\n  PASS prints\n  PASS captures\ntests: total=2 failed=0 passed=2 skipped=0\n",
			"teamcity": "no newline\n##teamcity[testSuiteStarted name='P'",
		} {
			out, err := exec.Command(bin, "test", runtimeFlag, "--format", format, dir).CombinedOutput()
			if err != nil || !strings.HasPrefix(string(out), want) {
				t.Fatalf("%s %s: %v\n%s", runtimeFlag, format, err, out)
			}
		}
	}
}

func TestTestOutput_ConcurrentWriters_LoseNothing(t *testing.T) {
	var out testOutput
	report := newTestFileReport("summary", &out, &out)
	var writers sync.WaitGroup
	writers.Go(func() {
		for range 1000 {
			_, _ = out.Write([]byte("tick\n"))
		}
	})
	for range 100 {
		report.add("A", &native.TestRun{Failures: []string{"fails: no"}})
	}
	writers.Wait()

	text := out.String()
	if strings.Count(text, "tick\n") != 1000 || strings.Count(text, "FAIL A: fails: no\n") != 100 {
		t.Fatalf("lost output:\n%s", text)
	}
}
