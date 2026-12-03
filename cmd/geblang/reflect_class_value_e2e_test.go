package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestReflectClassValueCachedAndBuilt runs reflect.class and reflect.module values fresh, from the .gbc cache, and as a built binary.
func TestReflectClassValueCachedAndBuilt(t *testing.T) {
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
	write("rcvdonor.gb", `module rcvdonor;
import reflect;
export class DP { int x; func DP(int x = 4) { this.x = x; } }
export enum Shade { Light }
export func build(any cls): any { return cls(x: 6); }
export func own(): any { return reflect.class("DP"); }
export func add(int a, int b = 1): int { return a + b; }
`)
	write("app.gb", `module app;
import io;
import reflect;
import rcvdonor;
class P { string a; func P(string a) { this.a = a; } }
class E extends Error {}
export func main(): int {
    any rp = reflect.class("P");
    io.println([typeof(rp), rp("pos").a, rp(a: "named").a, rp == P]);
    io.println(reflect.class("E")(...["err"]).message);
    any dp = reflect.class("rcvdonor.DP");
    io.println([rcvdonor.build(dp).x, rcvdonor.own() == rcvdonor.DP]);
    try { reflect.class("rcvdonor.Shade"); } catch (RuntimeError e) { io.println(e.message); }
    io.println(reflect.module("rcvdonor").add(b: 2, a: 1));
    return 0;
}
`)
	want := "[P, \"pos\", \"named\", true]\nerr\n[6, true]\nreflect.class \"rcvdonor.Shade\" is Shade, not class\n3\n"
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
