package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const genericNestedApp = `module app;

import io;
import generic_nested_donor as donor;
from generic_nested_donor import Q, Holder;

func show(any action): void {
    try {
        io.println("ok ${action()}");
    } catch (TypeError e) {
        io.println(e.message);
    }
}

export func main(list<string> args): int {
    any wrong = Holder<list<int>>([1]);
    show(func(): any { return donor.wrapList(Q(1)).item.length(); });
    show(func(): any { return donor.deep(Q(1))[0].item["a"].length(); });
    show(func(): any { return donor.takes(Q(1), Holder<list<Q>>([Q(2)])); });
    show(func(): any { return donor.fromSource(Q(1), donor.QSource()); });
    show(func(): any { return Holder.swrap(Q(1)).item.length(); });
    show(func(): any { return donor.Box(Q(1), Holder<list<Q>>([Q(2)])).wrap(Q(3)).item.length(); });
    show(func(): any { return donor.takes<Q>(Q(1), wrong); });
    return 0;
}
`

func TestGenericNestedInferenceAcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	donor, err := os.ReadFile("../../tests/crossmodule/generic_nested_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"geblang.yaml":            "name: nestedgenerics\nversion: 0.0.1\n",
		"generic_nested_donor.gb": string(donor),
		"app.gb":                  genericNestedApp,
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
	want := "ok 1\nok 1\nok 1\nok 1\nok 1\nok 1\ntakes expects Holder<list<generic_nested_donor.Q>> for parameter 'held', got Holder<list<int>>\n"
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
	out := filepath.Join(dir, "nestedgenerics")
	build := exec.Command(bin, "build", "--entry", "app", "--out", out, dir)
	if built, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	if got := run(out); got != want {
		t.Fatalf("built binary: got %q, want %q", got, want)
	}
}
