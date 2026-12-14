package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportedParentAssignmentAcrossCacheAndBuild(t *testing.T) {
	runSourceModuleRegression(t, "../../tests/crossmodule", "imported_parent_probe", []string{"imported_parent_base.gb", "imported_parent_probe.gb"})
}

func runSourceModuleRegression(t *testing.T, fixtureDir, module string, names []string, expected ...string) {
	cacheRoot := isolatedBytecodeCache(t)
	t.Helper()
	want := ""
	if len(expected) > 0 {
		want = expected[0]
	}
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: module_probe\nsource: .\n",
		"app.gb":       "module app; import " + module + "; export func main(): void { " + module + ".verify(); }",
		"runner.gb":    "import app; app.main();",
	}
	for _, name := range names {
		source, err := os.ReadFile(filepath.Join(fixtureDir, name))
		if err != nil {
			t.Fatal(err)
		}
		files[name] = string(source)
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(executable string, args ...string) {
		t.Helper()
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		if output, err := cmd.CombinedOutput(); err != nil || string(output) != want {
			t.Fatalf("%v: %v\n%s", cmd.Args, err, output)
		}
	}
	for _, args := range [][]string{{"run", "runner.gb"}, {"run", "runner.gb"}, {"--disable-vm", "runner.gb"}} {
		run(bin, args...)
	}
	cache, err := filepath.Glob(filepath.Join(cacheRoot, "*", "*.gbc"))
	if err != nil || len(cache) == 0 {
		t.Fatalf("cached bytecode missing: %v, %v", cache, err)
	}
	standalone := filepath.Join(t.TempDir(), "module-app")
	build := exec.Command(bin, "build", "--entry", "app", "--out", standalone, ".")
	build.Dir = dir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build module regression: %v\n%s", err, output)
	}
	cmd := exec.Command(standalone)
	cmd.Dir = t.TempDir()
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GEBLANG_STDLIB=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	if output, err := cmd.CombinedOutput(); err != nil || string(output) != want {
		t.Fatalf("standalone module regression: %v\n%s", err, output)
	}
}

func TestEngineDecisionsAcrossCacheAndBuild(t *testing.T) {
	runSourceModuleRegression(t, "../../tests/crossmodule", "engine_decisions_probe", []string{"engine_decisions_probe.gb", "engine_decisions_donor.gb"}, "engine-decisions-ok\n")
}

func TestAsyncTaskContextsAcrossCacheAndBuild(t *testing.T) {
	runSourceModuleRegression(t, "../../tests/crossmodule", "async_task_context_probe", []string{"async_task_context_probe.gb", "async_task_context_donor.gb"}, "async-task-context-ok\n")
}
