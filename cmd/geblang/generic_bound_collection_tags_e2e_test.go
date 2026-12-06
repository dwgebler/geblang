package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const genericBoundTagsApp = `module app;

import io;
import generic_bound_tags_donor as donor;

class Q {
    int v;
    func Q(int v) { this.v = v; }
}

func show(any action): void {
    try {
        action();
        io.println("accepted");
    } catch (TypeError e) {
        io.println(e.message);
    }
}

export func main(list<string> args): int {
    any l = donor.wrapList<Q>(Q(1));
    any d = donor.wrapDict<Q>(Q(1));
    any s = donor.wrapSet<Q>(Q(1));
    show(func(): void { l.item.push(donor.Q(1)); });
    show(func(): void { d.item["b"] = donor.Q(1); });
    show(func(): void { s.item.add(donor.Q(1)); });
    show(func(): void { l.item.push(Q(2)); });
    return 0;
}
`

func TestGenericBoundCollectionTagsAcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	donor, err := os.ReadFile("../../tests/crossmodule/generic_bound_tags_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"geblang.yaml":                "name: boundtags\nversion: 0.0.1\n",
		"generic_bound_tags_donor.gb": string(donor),
		"app.gb":                      genericBoundTagsApp,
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
	want := "cannot push generic_bound_tags_donor.Q to list<Q>\ncannot assign generic_bound_tags_donor.Q to dict<string, Q>\ncannot add generic_bound_tags_donor.Q to set<Q>\naccepted\n"
	for _, check := range []struct {
		name string
		args []string
	}{
		{name: "cold VM", args: []string{"app.gb"}},
		{name: "cached VM", args: []string{"app.gb"}},
		{name: "evaluator", args: []string{"--disable-vm", "app.gb"}},
	} {
		if got := run(bin, check.args...); got != want {
			t.Fatalf("%s: got %q, want %q", check.name, got, want)
		}
	}
	out := filepath.Join(dir, "boundtags")
	build := exec.Command(bin, "build", "--entry", "app", "--out", out, dir)
	if built, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	if got := run(out); got != want {
		t.Fatalf("built binary: got %q, want %q", got, want)
	}
}
