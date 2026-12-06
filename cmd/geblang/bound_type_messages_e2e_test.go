package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const boundTypeMessagesApp = `module app;

import io;
import bound_type_messages_donor as donor;

class Q { func Q() {} }

func drain(any g): void { for (v in g) {} }

func message(any action): string {
    try { action(); } catch (TypeError e) { return e.message; }
    return "accepted";
}

export func main(list<string> args): int {
    any p = donor.Pair<Q>(Q());
    io.println(message(func(): void { p.first = donor.Q(); }));
    io.println(message(func(): void { p.items = [1]; }));
    io.println(message(func(): void { drain(donor.produce<Q>(donor.Q())); }));
    return 0;
}
`

func TestBoundTypeMessagesAcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	donor, err := os.ReadFile("../../tests/crossmodule/bound_type_messages_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"geblang.yaml":                 "name: boundmessages\nversion: 0.0.1\n",
		"bound_type_messages_donor.gb": string(donor),
		"app.gb":                       boundTypeMessagesApp,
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
	want := "cannot assign bound_type_messages_donor.Q to T (Q) field Pair.first\n" +
		"cannot assign list to list<T> (list<Q>) field Pair.items (element at index 0 is int)\n" +
		"produce expects T (Q) yield, got bound_type_messages_donor.Q\n"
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
	out := filepath.Join(dir, "boundmessages")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	if got := run(out); got != want {
		t.Fatalf("built binary: got %q, want %q", got, want)
	}
}
