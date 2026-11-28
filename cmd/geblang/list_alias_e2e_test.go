package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestListAliasInstanceofAcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	cases, err := os.ReadFile("../../tests/generics/list_alias_cases.gb")
	if err != nil {
		t.Fatal(err)
	}
	donor, err := os.ReadFile("../../tests/crossmodule/list_alias_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"geblang.yaml":        "name: listalias\nversion: 0.0.1\n",
		"cases.gb":            "module cases;\n" + string(cases),
		"list_alias_donor.gb": string(donor),
		"app.gb": `module app;
import io;
import cases;
import list_alias_donor as donor;
from list_alias_donor import Ints;
export func main(list<string> args): int {
    any rows = [[1]];
    io.println(cases.directResults());
    io.println(cases.genericResults());
    io.println(cases.aliasResults());
    io.println(cases.classResults());
    io.println([rows instanceof Ints[], rows instanceof donor.Ints[], donor.arrayOf<int[]>(rows)]);
    io.println(cases.genericElementResults());
    any cells = [donor.Cell<int>(1)];
    donor.Cell<int>[] typed = [donor.Cell<int>(2)];
    io.println([cells instanceof list<donor.Cell<int>>, cells instanceof list<donor.Cell<string>>, typed instanceof donor.Cell<int>[], donor.countCells(typed)]);
    return 0;
}
`,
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
	want := strings.Join([]string{
		"[true, false, true, true, true, true, true, true, true, true, true, false]",
		"[true, false, false, true, false, true, false, true, false, true, false, true, true, true, false, true, false]",
		`[false, true, true, "rejected", 2, 2]`,
		"[true, true, false, true, true, true, false, true, false]",
		"[true, true, true]",
		`[2, 1, 1, 1, true, false, true, "rejected", "rejected", true, false]`,
		"[true, false, true, 1]",
	}, "\n") + "\n"
	for _, args := range [][]string{{"-m", "app"}, {"-m", "app"}, {"--disable-vm", "-m", "app"}} {
		if got := run(bin, args...); got != want {
			t.Fatalf("%v: got %q, want %q", args, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".geblang-cache")); err != nil {
		t.Fatalf("bytecode cache: %v", err)
	}
	out := filepath.Join(dir, "listalias")
	build := exec.Command(bin, "build", "--entry", "app", "--out", out, dir)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	for name := range files {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(filepath.Join(dir, ".geblang-cache")); err != nil {
		t.Fatal(err)
	}
	if got := run(out); got != want {
		t.Fatalf("source-independent binary: got %q, want %q", got, want)
	}
}
