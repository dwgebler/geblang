package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const entryIdentityApp = `module app;

import io;
import lib;

func takes(Part p): int { return 1; }
func maybe(?Part p): int { return 2; }
func gives(any v): Part { return v; }
func pick(Part p): string { return "part"; }
func pick(any p): string { return "any"; }

class Holder {
    Part slot;
    func take(Part p): int { return 3; }
}

class Part {}

func show(callable action): void {
    try {
        io.println("ok ${action()}");
    } catch (Error e) {
        io.println(e.message);
    }
}

export func main(list<string> args): int {
    any p = lib.Part();
    any byValue = pick;
    show(() => takes(p));
    show(() => maybe(p));
    show(() => gives(p));
    show(() => Holder().take(p));
    show(func(): void { any h = Holder(); h.slot = p; });
    show(() => pick(p));
    show(() => byValue(p));
    show(() => takes(Part()) + Holder().take(Part()));
    return 0;
}
`

const entryIdentityLib = `module lib;

export class Part {}
`

// TestEntryClassIdentityOnEveryPath pins that a program's own types reject a same-named module type in every run mode.
func TestEntryClassIdentityOnEveryPath(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: entryidentity\nversion: 0.0.1\n",
		"app.gb":       entryIdentityApp,
		"lib.gb":       entryIdentityLib,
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
	program := `takes expects Part for parameter 'p', got lib.Part
maybe expects ?Part for parameter 'p', got lib.Part
gives expects Part return, got lib.Part
Holder.take expects Part for parameter 'p', got lib.Part
cannot assign lib.Part to Part field Holder.slot
ok any
ok any
ok 4
`
	module := `takes expects app.Part for parameter 'p', got lib.Part
maybe expects ?app.Part for parameter 'p', got lib.Part
gives expects app.Part return, got lib.Part
Holder.take expects app.Part for parameter 'p', got lib.Part
cannot assign lib.Part to app.Part field Holder.slot
ok any
ok any
ok 4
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
	out := filepath.Join(dir, "entryidentity")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	check("built binary", program, run(out))
	check("built binary, warm extraction", program, run(out))
}
