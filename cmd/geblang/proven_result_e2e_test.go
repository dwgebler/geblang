package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestProvenResultChecksE2E pins proven and kept result checks on cold, cached, evaluator and built runs.
func TestProvenResultChecksE2E(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: app\nversion: 0.0.1\nsource: src\n",
		"src/shapes.gb": `module shapes;
func passthrough(any next): any { return next; }
export class RBox {
    func get(): int { return 1; }
}
export class RSub extends RBox {
    @passthrough
    func get(): string { return "remote"; }
}
`,
		"src/app.gb": `module app;
import io;
import shapes;

func passthrough(any next): any { return next; }

class Ops {
    static func next(int x): int { return x + 1; }
    static func leak(any v): int { return v; }
}

class Box {
    func get(): int { return 3; }
    func leak(any v): int { return v; }
}

class SubBox extends Box {
    @passthrough
    func get(): string { return "sub"; }
}

class LocalSub extends shapes.RSub {}

let b = Box();
let r = Box();
let ls = LocalSub();
init {
    r = SubBox();
}

func attempt(string label, callable body): void {
    try {
        io.println("${label} ${body()}");
    } catch (TypeError e) {
        io.println("${label} ${e.message}");
    }
}

export func main() {
    int t = 0;
    attempt("static", func(): int { t = t + Ops.next(1); return t; });
    attempt("static leak", func(): int { t = Ops.leak("x"); return t; });
    attempt("exact", func(): int { t = t + b.get(); return t; });
    attempt("exact leak", func(): int { t = b.leak("x"); return t; });
    attempt("rebound", func(): int { t = r.get(); return t; });
    attempt("cross-module", func(): int { t = ls.get(); return t; });
    any raw = {"a": 1};
    dict<string, int> d = raw as dict<string, int>;
    attempt("cast tag", func(): int { any s = "s"; d["b"] = s; return d.length(); });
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
	want := "static 2\n" +
		"static leak Ops.leak expects int return, got string\n" +
		"exact 5\n" +
		"exact leak Box.leak expects int return, got string\n" +
		"rebound type error: cannot assign string to int\n" +
		"cross-module type error: cannot assign string to int\n" +
		"cast tag cannot assign string to dict<string, int>\n"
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
