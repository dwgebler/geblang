package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const arrowMemberInferenceApp = `module app;

import io;
import shelf;

class Bag<T> {
    list<T> items = [];
    func add(T item): Bag<T> { this.items.push(item); return this; }
    func all(): list<T> { return this.items; }
}

class Words extends Bag<string> {}

export func main(list<string> args): int {
    let bag = Bag<string>();
    let added = bag.add("ab");
    io.println(added.all().map((s) => s.upper()));
    io.println(Words().add("cd").items.map((s) => s.upper()));
    Bag<int> nums = Bag<int>();
    io.println(nums.add(3).items.map((n) => n * 2));
    io.println(shelf.shout("ef"));
    return 0;
}
`

// TestArrowMemberInferenceOnEveryPath pins inference from local method results and generic fields on the cached and built paths, and that an imported class still needs written types.
func TestArrowMemberInferenceOnEveryPath(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: memberinference\nversion: 0.0.1\n",
		"app.gb":       arrowMemberInferenceApp,
		"shelf.gb":     "module shelf;\nexport class Shelf<T> {\n    list<T> items = [];\n    func add(T item): Shelf<T> { this.items.push(item); return this; }\n}\nexport func shout(string w): list<string> {\n    return Shelf<string>().add(w).items.map((s) => s.upper());\n}\n",
		"imported.gb":  "import io;\nimport shelf;\nio.println(shelf.Shelf<string>().add(\"x\").items.map((s) => s.upper()));\n",
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(path string, args ...string) (string, error) {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	want := "[\"AB\"]\n[\"CD\"]\n[6]\n[\"EF\"]\n"

	// Act and Assert
	for _, args := range [][]string{{"--disable-vm", "-m", "app"}, {"-m", "app"}, {"-m", "app"}} {
		if got, err := run(bin, args...); err != nil || got != want {
			t.Fatalf("%v: err=%v got\n%s\nwant\n%s", args, err, got, want)
		}
	}
	out := filepath.Join(dir, "memberinference")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	if got, err := run(out); err != nil || got != want {
		t.Fatalf("built binary: err=%v got\n%s", err, got)
	}
	for _, args := range [][]string{{"imported.gb"}, {"imported.gb"}, {"--disable-vm", "imported.gb"}, {"check", "imported.gb"}} {
		got, err := run(bin, args...)
		if err == nil || !strings.Contains(got, "arrow parameter s needs a type here") {
			t.Fatalf("%v: err=%v\n%s", args, err, got)
		}
	}
}
