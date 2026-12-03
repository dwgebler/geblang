package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestMagicCallNamedArgsCachedAndBuilt confirms named arguments reach dict-typed __call/__callStatic hooks across modules on a cached rerun and in a built binary.
func TestMagicCallNamedArgsCachedAndBuilt(t *testing.T) {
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
	write("proxies.gb", `module proxies;
export class Proxy {
    func __call(string name, list<any> args): any { return "list:${name}:${args}"; }
    func __call(string name, dict<string, any> named): any { return "named:${name}:${named}"; }
    func __call(string name, list<any> args, dict<string, any> named): any { return "both:${name}:${args}:${named}"; }
    static func __callStatic(string name, list<any> args, dict<string, any> named): any { return "sboth:${name}:${args}:${named}"; }
}
export func callFromDonor(any target): any { return target.fromDonor(1, flag: true); }
`)
	write("app.gb", `module app;
import io;
import proxies;
class Kid extends proxies.Proxy {
    func __call(string name, list<any> args, dict<string, any> named): any { return "kid:${name}:${args}:${named}"; }
}
export func main(): int {
    any p = proxies.Proxy();
    io.println(p.find(1));
    io.println(p.find(limit: 2));
    io.println(p.find(1, limit: 2));
    io.println(p.find(...{"limit": 3}));
    io.println(proxies.Proxy.make(size: 4));
    io.println(Kid.make(1, size: 4));
    io.println(Kid().find(1, limit: 2));
    io.println(Kid().find(limit: 2));
    io.println(proxies.callFromDonor(Kid()));
    return 0;
}
`)
	want := `list:find:[1]
named:find:{"limit": 2}
both:find:[1]:{"limit": 2}
named:find:{"limit": 3}
sboth:make:[]:{"size": 4}
sboth:make:[1]:{"size": 4}
kid:find:[1]:{"limit": 2}
named:find:{"limit": 2}
kid:fromDonor:[1]:{"flag": true}
`
	for _, pass := range []string{"first", "cached"} {
		run := exec.Command(bin, "run", "app.gb")
		run.Dir = dir
		got, err := run.CombinedOutput()
		if err != nil || string(got) != want {
			t.Fatalf("%s run: %v\n%s\nwant:\n%s", pass, err, got, want)
		}
	}
	out := filepath.Join(dir, "out", "app")
	build := exec.Command(bin, "build", "--entry", "app", "--out", out, ".")
	build.Dir = dir
	if combined, err := build.CombinedOutput(); err != nil {
		t.Fatalf("geblang build failed: %v\n%s", err, combined)
	}
	run := exec.Command(out)
	run.Dir = t.TempDir()
	got, err := run.CombinedOutput()
	if err != nil || string(got) != want {
		t.Fatalf("built binary: %v\n%s\nwant:\n%s", err, got, want)
	}
}
