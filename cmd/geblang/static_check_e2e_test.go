package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeFixtureFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

type laneResult struct {
	name   string
	output string
	failed bool
}

// runEveryLane runs the entry on each runtime lane and its cached rerun, the test file on both test runtimes, and check.
func runEveryLane(t *testing.T, bin, dir, entry, testFile string) []laneResult {
	t.Helper()
	var results []laneResult
	for _, lane := range []struct {
		name string
		args []string
	}{
		{name: "cold VM", args: []string{entry}},
		{name: "cached VM", args: []string{entry}},
		{name: "evaluator", args: []string{"--disable-vm", entry}},
		{name: "evaluator rerun", args: []string{"--disable-vm", entry}},
		{name: "test VM", args: []string{"test", testFile}},
		{name: "test VM cached", args: []string{"test", testFile}},
		{name: "test evaluator", args: []string{"test", "--runtime=evaluator", testFile}},
		{name: "check", args: []string{"check", entry}},
	} {
		cmd := exec.Command(bin, lane.args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		results = append(results, laneResult{name: lane.name, output: string(out), failed: err != nil})
	}
	return results
}

// rejectionMismatch describes how a lane failed to refuse the program with every want before running it, or returns "".
func rejectionMismatch(lane laneResult, wants ...string) string {
	if !lane.failed {
		return lane.name + ": succeeded, want rejection\n" + lane.output
	}
	for _, want := range wants {
		if !strings.Contains(lane.output, want) {
			return lane.name + ": output " + lane.output + " does not contain " + want
		}
	}
	if strings.Contains(lane.output, "ran") {
		return lane.name + ": program ran before rejection\n" + lane.output
	}
	return ""
}

func TestStaticCheck_UncalledTypeError_RejectedOnEveryLane(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"app.gb": `import io;
func takesInt(int x): int { return x; }
func never(): void { takesInt("s"); }
io.println("ran");
`,
		"app_test.gb": `import test;
func takesInt(int x): int { return x; }
func never(): void { takesInt("s"); }
import io;
class AppTest extends test.Test {
    @test
    func runs(): void { io.println("ran"); }
}
`,
	})

	lanes := runEveryLane(t, bin, dir, "app.gb", "app_test.gb")

	for _, lane := range lanes {
		if msg := rejectionMismatch(lane, "3:22", "takesInt expects int for parameter 'x', got string"); msg != "" {
			t.Fatal(msg)
		}
	}
}

func TestStaticCheck_UncalledTypeErrorInDonor_RejectedOnEveryLane(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"staticdonor.gb": `module staticdonor;
export func takesInt(int x): int { return x; }
func never(): void { takesInt("s"); }
export func ok(): int { return 1; }
`,
		"app.gb": `import io;
import staticdonor;
io.println("ran ${staticdonor.ok()}");
`,
		"app_test.gb": `import test;
import io;
import staticdonor;
class AppTest extends test.Test {
    @test
    func runs(): void { io.println("ran ${staticdonor.ok()}"); }
}
`,
	})

	lanes := runEveryLane(t, bin, dir, "app.gb", "app_test.gb")

	for _, lane := range lanes {
		if msg := rejectionMismatch(lane, "staticdonor", "3:22", "takesInt expects int for parameter 'x', got string"); msg != "" {
			t.Fatal(msg)
		}
	}
}
