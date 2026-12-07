package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const castMessageApp = `module app;

import io;
import lib;

class Part { func Part() {} }

enum Tone { Red }

class Box<T> {
    T item;
    func Box(T item) { this.item = item; }
}

func show(any action): void {
    try {
        action();
        io.println("ok");
    } catch (Error e) {
        io.println(e.message);
    }
}

export func main(list<string> args): int {
    any p = lib.part();
    any xs = [p];
    any d = {"a": p};
    any s = {p};
    any mine = Part();
    show(() => xs as list<Part>);
    show(() => xs as Part[]);
    show(() => [xs] as list<list<Part>>);
    show(() => xs as list<Part | int>);
    show(() => d as dict<string, Part>);
    show(() => s as set<Part>);
    show(() => p as Part);
    show(() => p as ?Part);
    show(() => [lib.tone()] as list<Tone>);
    show(() => [mine] as list<lib.Part>);
    show(func(): void { Part v = p; });
    show(func(): void { any b = lib.Box<Part>(Part()); b.item = p; });
    show(() => Box<Part>(p));
    show(() => lib.take(mine));
    return 0;
}
`

const castMessageLib = `module lib;

export class Part { func Part() {} }

export enum Tone { Red }

export class Box<T> {
    T item;
    func Box(T item) { this.item = item; }
}

export func part(): any { return Part(); }

export func tone(): any { return Tone.Red; }

export func take(Part p): int { return 1; }
`

// TestCastMessageNamesOtherModuleOnEveryPath pins one message per run mode: the program's own types read bare, -m names the entry module.
func TestCastMessageNamesOtherModuleOnEveryPath(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: castmessage\nversion: 0.0.1\n",
		"app.gb":       castMessageApp,
		"lib.gb":       castMessageLib,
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
	program := `cannot cast list to list<Part>: [0] is lib.Part, not Part
cannot cast list to list<Part>: [0] is lib.Part, not Part
cannot cast list to list<list<Part>>: [0][0] is lib.Part, not Part
cannot cast list to list<Part | int>: [0] is lib.Part, not Part | int
cannot cast dict to dict<string, Part>: ["a"] is lib.Part, not Part
cannot cast set to set<Part>: member <Part> is lib.Part, not Part
cannot cast lib.Part to Part
cannot cast lib.Part to ?Part
cannot cast list to list<Tone>: [0] is lib.Tone, not Tone
cannot cast list to list<lib.Part>: [0] is Part, not lib.Part
type error: cannot assign lib.Part to Part
cannot assign lib.Part to T (Part) field Box.item
Box expects Part for parameter 'item', got lib.Part
take expects lib.Part for parameter 'p', got Part
`
	module := `cannot cast list to list<app.Part>: [0] is lib.Part, not app.Part
cannot cast list to list<app.Part>: [0] is lib.Part, not app.Part
cannot cast list to list<list<app.Part>>: [0][0] is lib.Part, not app.Part
cannot cast list to list<app.Part | int>: [0] is lib.Part, not app.Part | int
cannot cast dict to dict<string, app.Part>: ["a"] is lib.Part, not app.Part
cannot cast set to set<app.Part>: member <Part> is lib.Part, not app.Part
cannot cast lib.Part to app.Part
cannot cast lib.Part to ?app.Part
cannot cast list to list<app.Tone>: [0] is lib.Tone, not app.Tone
cannot cast list to list<lib.Part>: [0] is app.Part, not lib.Part
type error: cannot assign lib.Part to app.Part
cannot assign lib.Part to T (app.Part) field Box.item
Box expects app.Part for parameter 'item', got lib.Part
take expects lib.Part for parameter 'p', got app.Part
`
	check := func(name, want, got string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: got\n%s\nwant\n%s", name, got, want)
		}
	}
	check("evaluator", program, run(bin, "--disable-vm", "app.gb"))
	check("cold VM", program, run(bin, "app.gb"))
	check("cached VM", program, run(bin, "app.gb"))
	check("-m cold VM", module, run(bin, "-m", "app"))
	check("-m cached VM", module, run(bin, "-m", "app"))
	check("-m evaluator", module, run(bin, "--disable-vm", "-m", "app"))
	out := filepath.Join(dir, "castmessage")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	check("built binary", program, run(out))
	check("built binary, warm extraction", program, run(out))
}
