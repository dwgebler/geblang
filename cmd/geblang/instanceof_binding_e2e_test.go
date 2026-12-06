package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const instanceofBindingApp = `module app;

import io;
import instanceof_binding_donor as donor;
from instanceof_binding_donor import Q as DQ;

class Q {
    int v;
    func Q(int v) { this.v = v; }
}

func isT<T>(any v): bool { return v instanceof T; }

export func main(list<string> args): int {
    io.println([
        isT<Q>(Q(1)),
        isT<Q>(donor.Q(1)),
        isT<DQ>(donor.Q(1)),
        donor.isT<Q>(Q(1)),
        donor.isT<Q>(donor.Q(1)),
        donor.isListT<Q>([donor.Q(1)]),
        donor.isListT<Q>([Q(1)]),
        donor.Checker<Q>().accepts(donor.Q(1)),
        donor.Checker<Q>().accepts(Q(1))
    ]);
    return 0;
}
`

func TestInstanceofBindingIdentityAcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	donor, err := os.ReadFile("../../tests/crossmodule/instanceof_binding_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"geblang.yaml":                "name: instanceofbinding\nversion: 0.0.1\n",
		"instanceof_binding_donor.gb": string(donor),
		"app.gb":                      instanceofBindingApp,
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
	want := "[true, false, true, true, false, false, true, false, true]\n"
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
	out := filepath.Join(dir, "instanceofbinding")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	if got := run(out); got != want {
		t.Fatalf("built binary: got %q, want %q", got, want)
	}
}
