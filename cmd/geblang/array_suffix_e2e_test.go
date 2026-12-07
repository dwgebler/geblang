package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const arraySuffixApp = `module app;

import io;

class Part {}

func rows(int[][] g): int { return g.length(); }

func show(callable action): void {
    try {
        io.println("ok ${action()}");
    } catch (Error e) {
        io.println(e.message);
    }
}

export func main(list<string> args): int {
    any flat = [1];
    show(() => [[1]] as int[][]);
    show(() => ([[Part()]] as Part[][]).length());
    show(() => flat as int[][]);
    show(() => rows(flat));
    show(() => rows([[1], [2]]));
    show(func(): any { int[][][] c = [[[1]]]; any open = c; open.push([1]); return c; });
    return 0;
}
`

// TestArraySuffixNestsOnEveryPath pins that every [] adds a list level on the cached and built paths too.
func TestArraySuffixNestsOnEveryPath(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: arraysuffix\nversion: 0.0.1\n",
		"app.gb":       arraySuffixApp,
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
	want := `ok [[1]]
ok 1
cannot cast list to list<list<int>>: [0] is int, not list<int>
rows expects int[][] for parameter 'g', got list (element at index 0 is int)
ok 2
cannot push list to list<list<list<int>>>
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
	out := filepath.Join(dir, "arraysuffix")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	check("built binary", run(out))
}
