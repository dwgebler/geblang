package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const genericLocalTagsApp = `module app;

import io;
import generic_local_tags_donor as donor;

class Q { func Q() {} }

func raw(any v): any { return v; }

func pushValue(any xs, any v): string {
    try { xs.push(v); } catch (TypeError e) { return e.message; }
    return "accepted";
}

func localList<T>(T x): any { list<T> xs = [x]; return xs; }

export func main(list<string> args): int {
    io.println(pushValue(localList<Q>(Q()), donor.Q()));
    io.println(pushValue(donor.wrap<Q>(Q()), donor.Q()));
    io.println(pushValue(donor.Holder<Q>(Q()).items(), donor.Q()));
    try {
        donor.declared<Q>(raw([donor.Q()]));
    } catch (TypeError e) {
        io.println(e.message);
    }
    return 0;
}
`

func TestGenericLocalCollectionTagsAcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	donor, err := os.ReadFile("../../tests/crossmodule/generic_local_tags_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"geblang.yaml":                "name: generictags\nversion: 0.0.1\n",
		"generic_local_tags_donor.gb": string(donor),
		"app.gb":                      genericLocalTagsApp,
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
	want := "cannot push generic_local_tags_donor.Q to list<Q>\n" +
		"cannot push generic_local_tags_donor.Q to list<Q>\n" +
		"cannot push generic_local_tags_donor.Q to list<Q>\n" +
		"type error: cannot assign list to list<T> (list<Q>) (element at index 0 is generic_local_tags_donor.Q)\n"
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
	out := filepath.Join(dir, "generictags")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	if got := run(out); got != want {
		t.Fatalf("built binary: got %q, want %q", got, want)
	}
}
