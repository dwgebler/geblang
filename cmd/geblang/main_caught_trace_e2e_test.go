package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestCaughtTraceInMainE2E pins errors caught in an exported main and in a module it imports to the same frames on every run path.
func TestCaughtTraceInMainE2E(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: app\nversion: 0.0.1\nsource: src\n",
		"src/helper.gb": `module helper;
import io;
import errors;

export func catcher(): void {
    any z = 0;
    try {
        let q = 1 / z;
    } catch (Error e) {
        let names = [];
        for (fr in errors.frames(e)) { names.push("${fr["function"]}:${fr["line"]}"); }
        io.println("helper ${names}");
    }
}
`,
		"src/app.gb": `module app;
import io;
import errors;
import helper;

export func main() {
    any z = 0;
    try { let q = 1 / z; } catch (Error e) {
        let names = [];
        for (fr in errors.frames(e)) { names.push("${fr["function"]}:${fr["line"]}"); }
        io.println("main ${names}");
    }
    helper.catcher();
}
`,
	}
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := "main [\"main:8\", \"<top level>:6\"]\nhelper [\"catcher:8\", \"main:13\", \"<top level>:6\"]\n"
	run := func(name string, args ...string) {
		t.Helper()
		out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
		if string(out) != want {
			t.Fatalf("%s output:\n%s\nwant:\n%s", name, out, want)
		}
	}
	src := filepath.Join(dir, "src", "app.gb")
	run("cold run", bin, src)
	run("cached run", bin, src)
	run("evaluator", bin, "--disable-vm", src)
	out := filepath.Join(dir, "out", "app")
	if buildOut, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("geblang build: %v\n%s", err, buildOut)
	}
	run("built binary", out)
}
