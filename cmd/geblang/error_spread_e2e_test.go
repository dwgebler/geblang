package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestErrorSpreadCachedAndBuilt runs spread construction of built-in errors and parent(...) spreads fresh, from the .gbc cache, and as a built binary.
func TestErrorSpreadCachedAndBuilt(t *testing.T) {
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
	write("esdonor.gb", `module esdonor;
export class Base { int x; int y; func Base(int x, int y = 0) { this.x = x; this.y = y; } }
export class Failure extends Error {}
export class Wrapped extends RuntimeError { func Wrapped(list<any> a) { parent(...a); } }
`)
	write("app.gb", `module app;
import io;
import esdonor;
class Local extends esdonor.Base { func Local(dict<string, any> d) { parent(...d); } }
class LocalFailure extends esdonor.Failure { func LocalFailure(list<any> a) { parent(...a); } }
class Keyed extends ValueError { func Keyed(dict<string, any> d) { parent(...d); } }
export func main(): int {
    io.println(RuntimeError(...["listed"]).message);
    io.println(TimeoutError(...{"message": "keyed"}).message);
    try { ValueError(...[1]); } catch (RuntimeError e) { io.println(e.message); }
    try { ValueError(...{"msg": "x"}); } catch (RuntimeError e) { io.println(e.message); }
    let l = Local({"y": 2, "x": 1});
    io.println([l.x, l.y]);
    io.println(LocalFailure(["local"]).message);
    io.println(esdonor.Wrapped(["wrapped"]).message);
    io.println(Keyed({"message": "parent keyed"}).message);
    return 0;
}
`)
	want := "listed\nkeyed\nValueError message must be string\nValueError has no parameter msg\n[1, 2]\nlocal\nwrapped\nparent keyed\n"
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
