package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDecoratorIdentityAndOrderAcrossCachedAndBuiltPaths(t *testing.T) {
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	for name, source := range map[string]string{
		"geblang.yaml": "name: decorator_order\nversion: 0.0.0\n",
		"marks.gb": `module marks;
list<string> seen = ["start"];
export func keep(any target): any { return target; }
export func post(any target, string path): any { return target; }
func note(any target, string label): any {
    seen.push(label);
    return target;
}
@note("Svc")
export class Svc {
    @note("Svc.run")
    func run(): string { return "run"; }
}
init {
    seen.push("end");
}
export func seenOrder(): list<string> { return seen; }
`,
		"app.gb": `module app;
import io;
import marks;
from marks import keep, post;
from marks import keep as kept;
list<string> calls = [];
func track(any target, string label): any {
    calls.push(label);
    return target;
}
@post("/y")
func handler(): string { return "h"; }
@kept
class Box {
    @track("Box.two")
    func two(int x): int { return x * 2; }
    @keep
    static func make(): string { return "made"; }
}
export func main(): void {
    io.println("${handler()} ${Box().two(4)} ${Box.make()} ${marks.Svc().run()}");
    io.println(calls);
    io.println(marks.seenOrder());
}
`,
		"runner.gb": "import app; app.main();\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const want = "h 8 made run\n[\"Box.two\"]\n[\"start\", \"Svc.run\", \"Svc\", \"end\"]\n"
	run := func(executable string, args ...string) {
		t.Helper()
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		if err != nil || string(output) != want {
			t.Fatalf("%v: %v\n%s", cmd.Args, err, output)
		}
	}
	for _, args := range [][]string{{"run", "runner.gb"}, {"run", "runner.gb"}, {"--disable-vm", "runner.gb"}} {
		run(bin, args...)
	}
	cache, err := filepath.Glob(filepath.Join(cacheRoot, "*", "*.gbc"))
	if err != nil || len(cache) == 0 {
		t.Fatalf("cache files=%v, error=%v", cache, err)
	}
	executable := filepath.Join(dir, "decorator-order")
	build := exec.Command(bin, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = dir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	for _, name := range []string{"marks.gb", "app.gb", "runner.gb"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	run(executable)
}
