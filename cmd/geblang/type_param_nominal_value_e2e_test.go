package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTypeParamNominalValue_AcrossCachedAndBuiltPaths(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: nominalvalue\nversion: 0.0.1\n",
		"shapes.gb": `module shapes;
export interface Shape { func area(): int; }
export enum Color { RED, GREEN }
export func give<T>(): any { return T; }
`,
		"app.gb": `module app;
import io;
import shapes;
from shapes import Shape, Color as Hue;
interface Local { func f(): int; }
enum Dir { UP, DOWN }
func give<T>(): any { return T; }
func held<T>(T x): any { let v = T; return v; }
export func main(list<string> args): int {
    io.println("${give<Local>()} ${held(Dir.UP)} ${give<Shape>()} ${give<Hue>()}");
    io.println([give<Local>() == Local, held(Dir.UP) == Dir, give<Hue>() == shapes.Color, shapes.give<Dir>() == Dir, shapes.give<Local>() == Local]);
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
	out := filepath.Join(dir, "nominalvalue")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	want := "<interface Local> <enum Dir> <interface Shape> <enum Color>\n[true, true, true, true, true]\n"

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
