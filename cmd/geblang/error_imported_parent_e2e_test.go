package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestErrorClassWithImportedParentCachedAndBuilt runs a local error class with imported ancestors fresh, from the .gbc cache, and as a built binary.
func TestErrorClassWithImportedParentCachedAndBuilt(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "geblang")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build geblang: %v\n%s", err, out)
	}
	dir := t.TempDir()
	write := func(rel, content string) {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("geblang.yaml", "name: app\nversion: 0.0.0\n")
	write("ebase.gb", `module ebase;
export class Base extends RuntimeError {}
export class WithField extends Error { int code = 9; }
`)
	write("emid.gb", `module emid;
import ebase;
export class Mid extends ebase.Base {}
export class MidField extends ebase.WithField {}
`)
	write("app.gb", `module app;
import io;
import ebase as eb;
from emid import Mid;
import emid;
class Local extends Mid {}
class Deeper extends Local {}
class Fielded extends emid.MidField {}
export func main(): int {
    try { throw Deeper("deep"); } catch (eb.Base e) { io.println("${typeof(e)} [${e.message}] ${e instanceof Error}"); }
    try { throw Local(message: "named"); } catch (RuntimeError e) { io.println("${typeof(e)} [${e.message}]"); }
    try { throw Fielded("f"); } catch (eb.WithField e) { io.println("${typeof(e)} [${e.message}] ${e.code}"); }
    return 0;
}
`)
	want := "Deeper [deep] true\nLocal [named]\nFielded [f] 9\n"
	for i := 0; i < 2; i++ {
		run := exec.Command(bin, "run", "app.gb")
		run.Dir = dir
		out, err := run.CombinedOutput()
		if err != nil || string(out) != want {
			t.Fatalf("run %d: %v\n%q, want %q", i, err, out, want)
		}
	}
	built := filepath.Join(dir, "out", "app")
	build := exec.Command(bin, "build", "--entry", "app", "--out", built, ".")
	build.Dir = dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("geblang build: %v\n%s", err, out)
	}
	run := exec.Command(built)
	run.Dir = t.TempDir()
	out, err := run.CombinedOutput()
	if err != nil || string(out) != want {
		t.Fatalf("built binary: %v\n%q, want %q", err, out, want)
	}
}
