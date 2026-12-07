package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestCallbackCallerLineE2E pins the caller frames of an error caught in a bound-method callback on every run path.
func TestCallbackCallerLineE2E(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: app\nversion: 0.0.1\nsource: src\n",
		"src/helper.gb": `module helper;
import io;
import errors;

export func show(string label, Error e): void {
    let names = [];
    for (fr in errors.frames(e)) { names.push("${fr["function"]}:${fr["line"]}"); }
    io.println("${label} ${names}");
}

export class Remote {
    func trace(int x): int {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { show("remote", e); }
        return x;
    }
    func selfMap(): void { [1].map(this.trace); }
}
`,
		"src/app.gb": `module app;
import helper;

class Local {
    func trace(int x): int {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { helper.show("local", e); }
        return x;
    }
}

export func main() {
    [1].map(Local().trace);
    helper.Remote().selfMap();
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
	want := "local [\"Local.trace:7\", \"main:13\", \"<top level>:12\"]\n" +
		"remote [\"Remote.trace:14\", \"Remote.selfMap:17\", \"main:14\", \"<top level>:12\"]\n"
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
