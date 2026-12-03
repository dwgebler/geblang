package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestWrapperRunCaughtTraceE2E pins errors caught in wrapper runs (imported parent constructor, decorated method, callback, implicit dunder) on every run path.
func TestWrapperRunCaughtTraceE2E(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: app\nversion: 0.0.1\nsource: src\n",
		"src/donor.gb": `module donor;
import io;
import errors;

export func catcher(string label): void {
    any z = 0;
    try {
        let q = 1 / z;
    } catch (Error e) {
        let names = [];
        for (fr in errors.frames(e)) { names.push("${fr["function"]}:${fr["line"]}"); }
        io.println("${label} ${names}");
    }
}

export class Base {
    func Base() {
        catcher("parent");
    }
}

export class Dun {
    func __string(): string {
        catcher("dunder");
        return "d";
    }
}
`,
		"src/app.gb": `module app;
import io;
import donor;

func wrap(any fn): any {
    return () => fn();
}

class Kid extends donor.Base {
    func Kid() {
        parent();
    }
}

class K {
    @wrap
    func run(): void {
        donor.catcher("decorated");
    }
}

func mapped(): void {
    let tag = "t";
    let r = [1].map((int i) => {
        donor.catcher("callback");
        return tag;
    });
}

export func main() {
    Kid();
    K().run();
    mapped();
    let s = "${donor.Dun()}";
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
	want := strings.Join([]string{
		`parent ["catcher:8", "Base.Base:18", "Kid.Kid:11", "main:31", "<top level>:30"]`,
		`decorated ["catcher:8", "run:18", "K.run:6", "main:32", "<top level>:30"]`,
		`callback ["catcher:8", "<closure>:25", "mapped:24", "main:33", "<top level>:30"]`,
		`dunder ["catcher:8", "Dun.__string:24", "main:34", "<top level>:30"]`,
	}, "\n") + "\n"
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

// TestDecoratedTestMethodTraceE2E pins the frames of an error caught in a decorated test method on both runtimes, cold and cached.
func TestDecoratedTestMethodTraceE2E(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	src := filepath.Join(dir, "deco_trace_test.gb")
	source := `import test;
import io;
import errors;

func wrap(any fn): any {
    return () => fn();
}

class DecoTraceTest extends test.Test {
    @test
    @wrap
    func caught(): void {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) {
            let names = [];
            for (fr in errors.frames(e)) { names.push("${fr["function"]}:${fr["line"]}"); }
            io.println("frames: ${names}");
        }
    }
}
`
	if err := os.WriteFile(src, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	frames := func(args ...string) string {
		out, err := exec.Command(bin, append([]string{"test"}, append(args, src)...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("geblang test %v: %v\n%s", args, err, out)
		}
		for _, line := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(line, "frames: ") {
				return line
			}
		}
		t.Fatalf("no frames line in:\n%s", out)
		return ""
	}
	cold := frames()
	if !strings.HasPrefix(cold, `frames: ["caught:14", "DecoTraceTest.caught:6", "<top level>:`) || strings.HasSuffix(cold, `"<top level>:0"]`) {
		t.Fatalf("vm frames: %s", cold)
	}
	if warm := frames(); warm != cold {
		t.Fatalf("cached run differs: %s vs %s", warm, cold)
	}
	if eval := frames("--runtime=evaluator"); eval != cold {
		t.Fatalf("evaluator differs: %s vs vm %s", eval, cold)
	}
}
