package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const importedAliasLiteralLib = `module shapes;

export class Part {}

export type Grid = Part[];

export func take(Grid g): int { return g.length(); }
`

const importedAliasLiteralApp = `module app;

import io;
import shapes;

func theirs(shapes.Grid g): int { return g.length(); }

func show(callable action): void {
    try {
        io.println("ok ${action()}");
    } catch (Error e) {
        io.println(e.message);
    }
}

export func main(list<string> args): int {
    any p = shapes.Part();
    any one = 1;
    show(() => theirs([p]));
    show(() => shapes.take([p, p]));
    show(() => theirs([one]));
    show(() => [p] instanceof shapes.Grid);
    return 0;
}
`

// TestImportedAliasLiteralOnEveryPath pins that a literal passed to an imported alias parameter loads on the cached and built paths too.
func TestImportedAliasLiteralOnEveryPath(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: aliasliteral\nversion: 0.0.1\n",
		"shapes.gb":    importedAliasLiteralLib,
		"app.gb":       importedAliasLiteralApp,
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(path string, args ...string) string {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	want := `ok 1
ok 2
theirs expects shapes.Part[] for parameter 'g', got list (element at index 0 is int)
ok true
`
	check := func(name, got string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: got\n%s\nwant\n%s", name, got, want)
		}
	}
	check("evaluator", run(bin, "--disable-vm", "app.gb"))
	check("cold VM", run(bin, "app.gb"))
	check("cached VM", run(bin, "app.gb"))
	check("-m evaluator", run(bin, "--disable-vm", "-m", "app"))
	check("-m cached VM", run(bin, "-m", "app"))
	out := filepath.Join(dir, "aliasliteral")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	check("built binary", run(out))
	if checked, err := exec.Command(bin, "check", "--strict", filepath.Join(dir, "app.gb")).CombinedOutput(); err != nil {
		t.Fatalf("check: %v\n%s", err, checked)
	}
}
