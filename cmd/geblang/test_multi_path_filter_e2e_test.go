package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const filterCorpusFile = `import test;
class AlphaTest extends test.Test {
    @test func loginWorks(): void { this.assertTrue(true); }
    @test func logoutWorks(): void { this.assertTrue(true); }
}
class BetaTest extends test.Test {
    @test func loginFails(): void { this.assertTrue(true); }
}
`

const gammaCorpusFile = `import test;
class GammaTest extends test.Test {
    @test func root(): void { this.assertTrue(true); }
}
`

func runGeblangTest(t *testing.T, args ...string) (string, int) {
	t.Helper()
	bin := buildGeblangBinary(t, false)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, bin, append([]string{"test"}, args...)...).CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("test command timed out: %s", output)
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return string(output), exit.ExitCode()
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(output), 0
}

func TestGeblangTest_MultiplePathsRunInArgumentOrderOnce(t *testing.T) {
	for _, rt := range []string{"vm", "evaluator"} {
		t.Run(rt, func(t *testing.T) {
			// Arrange
			dir := writeTestCorpus(t, map[string]string{"a/one_test.gb": filterCorpusFile, "b/two_test.gb": gammaCorpusFile})
			a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")

			// Act
			output, code := runGeblangTest(t, "--runtime", rt, "--verbose", b, a, filepath.Join(b, "two_test.gb"))

			// Assert
			gamma, alpha := strings.Index(output, "GammaTest"), strings.Index(output, "AlphaTest")
			if code != 0 || gamma < 0 || alpha < gamma || strings.Count(output, "GammaTest") != 1 || !strings.Contains(output, "total=4 failed=0") {
				t.Fatalf("exit %d, output:\n%s", code, output)
			}
		})
	}
}

func TestGeblangTest_EachPathFindsItsOwnLedger(t *testing.T) {
	ledger := "| key | file | reason | date |\n|-----|------|--------|------|\n| gap | partial_test.gb | known gap | 2026-12-13 |\n"
	for _, jobs := range []string{"1", "2"} {
		t.Run("jobs="+jobs, func(t *testing.T) {
			// Arrange
			dir := writeTestCorpus(t, map[string]string{
				"x/partial_test.gb":      "# @vm-divergence: gap\n" + parityGapTestFile,
				"x/KNOWN_DIVERGENCES.md": ledger,
				"y/partial_test.gb":      "# @vm-divergence: gap\n" + parityGapTestFile,
				"y/KNOWN_DIVERGENCES.md": ledger,
			})

			// Act
			output, code := runGeblangTest(t, "--jobs", jobs, filepath.Join(dir, "x"), filepath.Join(dir, "y"))

			// Assert
			if code != 0 || !strings.Contains(output, "accepted divergences: 2 file(s)") {
				t.Fatalf("exit %d, output:\n%s", code, output)
			}
		})
	}
}

func TestGeblangTest_NamePatternsSelectTests(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"filter on class and method", []string{"--filter", "alpha*.LOG*"}, "total=2 failed=0"},
		{"filter without a dot matches a method", []string{"--filter", "login*"}, "total=2 failed=0"},
		{"filter without a dot matches a class", []string{"--filter", "gamma*"}, "total=1 failed=0"},
		{"filters are alternatives", []string{"--filter", "gamma*", "--filter", "*.logout*"}, "total=2 failed=0"},
		{"class and method globs combine", []string{"--class", "*a*test", "--method", "*out*"}, "total=1 failed=0"},
		{"repeated class globs", []string{"--class", "beta*", "--class", "gamma*"}, "total=2 failed=0"},
		{"workers receive the filters", []string{"--jobs", "2", "--filter", "*.login*"}, "total=2 failed=0"},
	}
	for _, rt := range []string{"vm", "evaluator"} {
		for _, tc := range cases {
			t.Run(rt+"/"+tc.name, func(t *testing.T) {
				// Arrange
				dir := writeTestCorpus(t, map[string]string{"one_test.gb": filterCorpusFile, "two_test.gb": gammaCorpusFile})
				args := append(append([]string{"--runtime", rt}, tc.args...), dir)

				// Act
				output, code := runGeblangTest(t, args...)

				// Assert
				if code != 0 || !strings.Contains(output, tc.want) {
					t.Fatalf("exit %d, want %q, output:\n%s", code, tc.want, output)
				}
			})
		}
	}
}

func TestGeblangTest_FilterMatchingNothingFails(t *testing.T) {
	// Arrange
	dir := writeTestCorpus(t, map[string]string{"one_test.gb": filterCorpusFile})

	// Act
	output, code := runGeblangTest(t, "--filter", "gamma", dir)

	// Assert
	if code != 1 || !strings.Contains(output, "no tests matched the filters") {
		t.Fatalf("exit %d, output:\n%s", code, output)
	}
}

func TestGeblangTest_MalformedPatternIsAUsageError(t *testing.T) {
	// Arrange
	dir := writeTestCorpus(t, map[string]string{"one_test.gb": filterCorpusFile})

	// Act
	output, code := runGeblangTest(t, "--method", "[", dir)

	// Assert
	if code != 2 || !strings.Contains(output, `invalid test pattern "["`) {
		t.Fatalf("exit %d, output:\n%s", code, output)
	}
}

func TestGeblangTest_UnselectedClassIsNotSetUp(t *testing.T) {
	for _, rt := range []string{"vm", "evaluator"} {
		t.Run(rt, func(t *testing.T) {
			// Arrange
			dir := writeTestCorpus(t, map[string]string{"noisy_test.gb": `import io;
import test;
class QuietTest extends test.Test {
    @test func wanted(): void { this.assertTrue(true); }
}
class NoisyTest extends test.Test {
    func setupClass(): void { io.println("NOISY SETUP RAN"); }
    @test func other(): void { this.assertTrue(true); }
}
`})

			// Act
			output, code := runGeblangTest(t, "--runtime", rt, "--filter", "wanted", dir)

			// Assert
			if code != 0 || strings.Contains(output, "NOISY SETUP RAN") || !strings.Contains(output, "total=1 failed=0") {
				t.Fatalf("exit %d, output:\n%s", code, output)
			}
		})
	}
}
