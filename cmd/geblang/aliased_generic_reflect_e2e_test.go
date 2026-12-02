package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestAliasedGenericAndOverloadLocation_AcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: aliasreflect\nversion: 0.0.1\n",
		"gcd.gb": `module gcd;
export interface Holder<T> { func get(): T; }
export func ov(int x): int { return x; }
export func ov(string x): string { return x; }
export func single(int x): int { return x; }
`,
		"app.gb": `module app;
import io;
import reflect;
import gcd;
from gcd import Holder as RH;
class AlH implements RH<string> {
    func AlH() {}
    func get(): string { return "s"; }
}
func local(int x): int { return x; }
func local(string x): string { return x; }
func top(): int { return 1; }
func dyn(any v): any { return v; }
export func main(list<string> args): int {
    io.println(AlH() instanceof RH<string>);
    io.println(AlH() instanceof RH<int>);
    try { RH<int> h = dyn(AlH()); io.println("accepted"); } catch (TypeError e) { io.println("TypeError"); }
    io.println(reflect.location(local));
    io.println(reflect.location(gcd.ov));
    io.println(reflect.location(reflect.function("gcd.ov")));
    io.println(reflect.location(gcd.single)["line"]);
    io.println(reflect.function("Top"));
    io.println(reflect.function("top") != null);
    return 0;
}
`,
	})
	run := func(path string, args ...string) string {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %s %v: %v\n%s", path, args, err, out)
		}
		return string(out)
	}
	out := filepath.Join(dir, "aliasreflect")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}

	results := map[string]string{
		"cold VM":      run(bin, "-m", "app"),
		"cached VM":    run(bin, "-m", "app"),
		"evaluator":    run(bin, "--disable-vm", "-m", "app"),
		"built binary": run(out),
	}

	want := "true\nfalse\nTypeError\nnull\nnull\nnull\n5\nnull\ntrue\n"
	for lane, got := range results {
		if got != want {
			t.Fatalf("%s: got %q, want %q", lane, got, want)
		}
	}
}
