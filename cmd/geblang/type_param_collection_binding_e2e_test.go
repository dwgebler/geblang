package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTypeParamCollectionBinding_RaisesAcrossCachedAndBuiltPaths(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: collectionbinding\nversion: 0.0.1\n",
		"lib.gb": `module lib;
export func name<T>(T x): string {
    try { return "${T.type}"; } catch (TypeError e) { return e.message; }
}
`,
		"app.gb": `module app;
import io;
import lib;
func value<T>(T x): string {
    try { let v = T; return "${v}"; } catch (TypeError e) { return e.message; }
}
func make<T>(): string {
    try { return "${T()}"; } catch (TypeError e) { return e.message; }
}
export func main(list<string> args): int {
    io.println(lib.name([1]));
    io.println(value({"a": 1}));
    io.println(make<set>());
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
	out := filepath.Join(dir, "collectionbinding")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	want := "type parameter T is bound to list, which is not a class\n" +
		"type parameter T is bound to dict, which is not a class\n" +
		"type parameter T is bound to set, which is not a class\n"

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
