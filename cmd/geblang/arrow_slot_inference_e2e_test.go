package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const arrowSlotApp = `module app;

import io;

class Hooks<T> {
    func(T item): T map = (item) => item;
    list<func(T item): string> watchers = [];
}

func twice(func(int n): int f = (n) => n * 2): int {
    return f(5);
}

export func main(list<string> args): int {
    func(string s): string up = (s) => s.upper();
    Hooks<string> h = Hooks<string>();
    h.map = (s) => s + "!";
    h.watchers.push((s) => s.length() as string);
    dict<string, func(int x): int> ops = {"neg": (x) => -x};
    io.println(up("a"));
    io.println((h.map)("b"));
    io.println(h.watchers[0]("ccc"));
    io.println(ops["neg"](4));
    io.println(twice());
    return 0;
}
`

// TestArrowSlotInferenceOnEveryPath pins slot-typed arrow inference on the cached VM run and the built binary too.
func TestArrowSlotInferenceOnEveryPath(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: arrowslots\nversion: 0.0.1\n",
		"app.gb":       arrowSlotApp,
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
	want := "A\nb!\n3\n-4\n10\n"
	check := func(name, got string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: got\n%s\nwant\n%s", name, got, want)
		}
	}

	// Act and Assert
	check("evaluator", run(bin, "--disable-vm", "-m", "app"))
	check("cold VM", run(bin, "-m", "app"))
	check("cached VM", run(bin, "-m", "app"))
	out := filepath.Join(dir, "arrowslots")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	check("built binary", run(out))
}
