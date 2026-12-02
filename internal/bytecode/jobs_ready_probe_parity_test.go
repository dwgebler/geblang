package bytecode_test

import (
	"os"
	"strings"
	"testing"
)

func TestParityJobsSplitReadinessProbes(t *testing.T) {
	source, err := os.ReadFile("../../tests/stdlib/jobs_clock_probe.gb")
	if err != nil {
		t.Fatal(err)
	}
	const want = "due,scheduled,immediate,\n"
	ev, vm := parityOutputsStdlib(t, strings.Replace(string(source), "module jobs_clock_probe;", "import io;", 1)+"\nio.println(mixedReadiness());")
	if ev != want || vm != want {
		t.Fatalf("single file:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
	dir := t.TempDir()
	writeModule(t, dir, "jobs_clock_probe", string(source))
	ev, vm = parityOutputsModulesDir(t, dir, "import io;\nimport jobs_clock_probe;\nio.println(jobs_clock_probe.mixedReadiness());")
	if ev != want || vm != want {
		t.Fatalf("imported:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
