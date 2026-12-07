package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestEntryModuleRunsCodeBelowInitBeforeMain(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: initorder\nversion: 0.0.1\n",
		"lib.gb": `module lib;
let trail = ["above"];
init {
    trail.push("init");
    trail.push(late());
}
let below = mark("below");
func late(): string { return "late"; }
func mark(string s): string { trail.push(s); return s; }
class Later { func tag(): string { return "class"; } }
export func snapshot(): string { return "${trail} ${Later().tag()}"; }
`,
		"app.gb": `module app;
import io;
import lib;
list<string> order = ["above"];
init {
    order.push("init");
    order.push(helper());
}
let after = 6;
let marked = mark("below");
func helper(): string { return "helper"; }
func mark(string s): string { order.push(s); return s; }
class Late { func name(): string { return "class"; } }
export func main(list<string> args): void {
    order.push(Late().name());
    order.push("main");
    io.println("${order} after=${after}");
    io.println(lib.snapshot());
}
`,
		"plain.gb": `module plain;
import io;
let ls = 5;
init { io.println("init"); }
let after = 6;
export func main(): int {
    io.println(after);
    return 3;
}
`,
	})
	run := func(wantCode int, path string, args ...string) string {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		code := 0
		if exitErr, ok := err.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
		} else if err != nil {
			t.Fatalf("run %s %v: %v\n%s", path, args, err, out)
		}
		if code != wantCode {
			t.Fatalf("run %s %v: exit %d, want %d\n%s", path, args, code, wantCode, out)
		}
		return string(out)
	}
	out := filepath.Join(dir, "initorder")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	want := `["above", "init", "helper", "below", "class", "main"] after=6
["above", "init", "late", "below"] class
`
	lanes := map[string]string{
		"run cold":       run(0, bin, "run", "app.gb"),
		"run cached":     run(0, bin, "run", "app.gb"),
		"run evaluator":  run(0, bin, "run", "--disable-vm", "app.gb"),
		"module cold":    run(0, bin, "-m", "app"),
		"module cached":  run(0, bin, "-m", "app"),
		"module eval":    run(0, bin, "--disable-vm", "-m", "app"),
		"built binary":   run(0, out),
		"built repeated": run(0, out),
	}
	for name, got := range lanes {
		if got != want {
			t.Fatalf("%s:\n%s\nwant:\n%s", name, got, want)
		}
	}
	for _, args := range [][]string{{"run", "plain.gb"}, {"run", "plain.gb"}, {"run", "--disable-vm", "plain.gb"}} {
		if got := run(3, bin, args...); got != "init\n6\n" {
			t.Fatalf("%v: got %q", args, got)
		}
	}
}
