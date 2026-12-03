package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestErrorMessageRulesCachedAndBuilt runs cross-module error construction fresh, from the .gbc cache, and as a built binary.
func TestErrorMessageRulesCachedAndBuilt(t *testing.T) {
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
	write("emrdonor.gb", `module emrdonor;
export class Plain extends Error {}
export class Ignores extends Error { func Ignores(string m) {} }
export class Sized { int w; int h; func Sized(int w, int h = 1) { this.w = w; this.h = h; } }
export func makeNamed(any cls): any { return cls(message: "from donor"); }
export func makeWith(any cls, any message): any { return cls(message); }
export class Rooted extends Error { int code = 4; func Rooted() { parent("root"); } }
export class Fielded extends Rooted {}
`)
	write("app.gb", `module app;
import io;
import emrdonor;
class Local extends emrdonor.Plain {}
class Forwards extends emrdonor.Ignores { func Forwards(string m) { parent(m); } }
class ViaParent extends emrdonor.Plain { func ViaParent() { parent(message: "via parent"); } }
class ViaFielded extends emrdonor.Fielded { func ViaFielded(any m) { parent(m); } }
export func main(): int {
    any sized = emrdonor.Sized;
    io.println([sized(w: 3).w, sized(w: 3).h]);
    any plain = emrdonor.Plain;
    io.println(plain(message: "named").message);
    any local = Local;
    io.println(local(message: "local").message);
    io.println(emrdonor.makeNamed(Local).message);
    io.println("[${emrdonor.Ignores("a").message}] [${Forwards("b").message}]");
    any five = 5;
    try { emrdonor.makeWith(Local, five); } catch (RuntimeError e) { io.println(e.message); }
    try { plain(message: five); } catch (RuntimeError e) { io.println(e.message); }
    io.println(ViaParent().message);
    any vf = ViaFielded("fielded");
    io.println([vf.message, vf.code]);
    try { ViaFielded(five); } catch (RuntimeError e) { io.println(e.message); }
    return 0;
}
`)
	want := "[3, 1]\nnamed\nlocal\nfrom donor\n[] []\nLocal message must be string\nPlain message must be string\nvia parent\n[\"fielded\", 4]\nFielded message must be string\n"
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
