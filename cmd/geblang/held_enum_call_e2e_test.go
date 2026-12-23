package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestHeldEnumCall_NotCallableAcrossCachedAndBuiltPaths(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: heldenum\nversion: 0.0.1\n",
		"lib.gb":       "module lib;\nexport enum Color { RED, GREEN }\n",
		"app.gb": `module app;
import io;
import lib;
enum Dir { UP }
export func main(list<string> args): int {
    any x = Dir;
    any y = lib.Color;
    try { x(); } catch (RuntimeError e) { io.println(e.message); }
    try { y(1); } catch (RuntimeError e) { io.println(e.message); }
    return 0;
}
`,
	})
	run := func(path string, args ...string) string {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %s %v: %v\n%s", path, args, err, out)
		}
		return string(out)
	}
	out := filepath.Join(dir, "heldenum")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	want := "x is not callable\ny is not callable\n"

	// Act
	results := map[string]string{
		"cold VM":      run(bin, "-m", "app"),
		"cached VM":    run(bin, "-m", "app"),
		"evaluator":    run(bin, "--disable-vm", "-m", "app"),
		"built binary": run(out),
	}

	// Assert
	for lane, got := range results {
		if got != want {
			t.Fatalf("%s: got %q, want %q", lane, got, want)
		}
	}
}
