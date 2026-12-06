package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const collectionElementIdentityApp = `module app;

import io;
import collection_element_identity_donor as donor;
from collection_element_identity_donor import Q as DQ;

class Q {
    int v;
    func Q(int v) { this.v = v; }
}

func raw(any v): any { return v; }

export func main(list<string> args): int {
    list<DQ> tagged = [DQ(1)];
    io.println([
        tagged instanceof list<donor.Q>,
        tagged instanceof list<Q>,
        raw([Q(1)]) instanceof list<DQ>,
        raw([Q(1)]) instanceof list<Q>,
        raw([DQ(1)]) instanceof list<Q>,
        donor.isListQ(raw([Q(1)])),
        donor.isListT<Q>(raw([Q(1)])),
        donor.taggedQs() instanceof list<DQ>
    ]);
    return 0;
}
`

func TestCollectionElementIdentityAcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	donor, err := os.ReadFile("../../tests/crossmodule/collection_element_identity_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"geblang.yaml":                         "name: elementidentity\nversion: 0.0.1\n",
		"collection_element_identity_donor.gb": string(donor),
		"app.gb":                               collectionElementIdentityApp,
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
	want := "[true, false, false, true, false, false, true, true]\n"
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
	out := filepath.Join(dir, "elementidentity")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	if got := run(out); got != want {
		t.Fatalf("built binary: got %q, want %q", got, want)
	}
}
