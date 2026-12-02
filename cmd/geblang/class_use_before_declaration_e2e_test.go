package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestClassUseBeforeDeclarationAcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	for name, source := range map[string]string{
		"geblang.yaml": "name: class_order\nversion: 0.0.0\n",
		"shapes.gb": `module shapes;
func make(): any { return Shape("s"); }
func tone(): any { return Tone.Warm; }
func attempt(any f): string {
    try {
        return "${f()}";
    } catch (RuntimeError e) {
        return e.message;
    }
}
string early = attempt(func(): any { return make().name; });
string earlyTone = attempt(tone);
export class Shape {
    string name;
    func Shape(string name) { this.name = name; }
}
enum Tone { Warm, Cool }
export func results(): list<string> { return [early, earlyTone, attempt(func(): any { return make().name; }), attempt(tone)]; }
`,
		"app.gb": `module app;
import io;
import shapes;
export func main(): void {
    io.println(Box(2).v);
    io.println(shapes.results());
}
class Box {
    int v;
    func Box(int v) { this.v = v; }
}
`,
		"runner.gb": `import io;
import app;
func make(): any { return Box(1).v; }
try {
    make();
} catch (RuntimeError e) {
    io.println(e.message);
}
class Box {
    int v;
    func Box(int v) { this.v = v; }
}
io.println(make());
app.main();
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	appBody := "2\n[\"\\\"Shape\\\" is not declared\", \"\\\"Tone\\\" is not declared\", \"s\", \"Tone.Warm\"]\n"
	run := func(want string, executable string, args ...string) {
		t.Helper()
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		if err != nil || string(output) != want {
			t.Fatalf("%v: %v\n%s", cmd.Args, err, output)
		}
	}
	runnerWant := "\"Box\" is not declared\n1\n" + appBody
	for _, args := range [][]string{{"run", "runner.gb"}, {"run", "runner.gb"}, {"--disable-vm", "runner.gb"}} {
		run(runnerWant, bin, args...)
	}
	executable := filepath.Join(dir, "class-order")
	build := exec.Command(bin, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = dir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	for _, name := range []string{"shapes.gb", "app.gb", "runner.gb"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	run(appBody, executable)
}
