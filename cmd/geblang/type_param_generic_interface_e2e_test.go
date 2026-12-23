package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTypeParamGenericInterfaceValue_AcrossCachedAndBuiltPaths(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: genericiface\nversion: 0.0.1\n",
		"lib.gb": `module lib;
export interface Holder<V> { func get(): V; }
export func give<T>(): any { return T; }
`,
		"app.gb": `module app;
import io;
import lib;
interface LocalH<V> { func get(): V; }
func give<T>(): any { return T; }
export func main(list<string> args): int {
    io.println("${give<lib.Holder<int>>()} ${lib.give<LocalH<int>>()}");
    io.println([give<lib.Holder<int>>() == lib.Holder, lib.give<LocalH<int>>() == LocalH]);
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
	out := filepath.Join(dir, "genericiface")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	want := "<interface Holder> <interface LocalH>\n[true, true]\n"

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
