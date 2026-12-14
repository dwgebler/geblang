package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestInheritedOverloadsAcrossCachedAndBuiltPaths(t *testing.T) {
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	project := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: overloadapp\nversion: 0.0.0\n",
		"donor.gb": `module donor;
export class Formatter {
    func format(string s): string { return "str:" + s; }
    func format(int n): string { return "int:${n}"; }
    static func make(string s): string { return "smake:" + s; }
    static func make(int n): string { return "imake:${n}"; }
}
`,
		"app.gb": `module app;
import donor;
import io;
class Local {
    func format(string s): string { return "s:" + s; }
    func format(int n): string { return "i:${n}"; }
}
class LocalLoud extends Local {
    func format(any v): string { return "any:${v}"; }
}
class Loud extends donor.Formatter {
    func format(string s): string { return "LOUD:" + s; }
    static func make(bool b): string { return "bmake:${b}"; }
}
func show(donor.Formatter f, any value): string { return f.format(value); }
export func main(): void {
    LocalLoud ll = LocalLoud();
    io.println(ll.format("a"));
    io.println(ll.format(true));
    Local asLocal = LocalLoud();
    io.println(asLocal.format(1));
    Loud loud = Loud();
    io.println(loud.format(2));
    io.println(loud.format("b"));
    io.println(show(Loud(), 3));
    io.println(Loud.make(4));
    io.println(Loud.make(false));
}
`,
		"runner.gb": "import app;\napp.main();\n",
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(project, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := "any:a\nany:true\nany:1\nint:2\nLOUD:b\nint:3\nimake:4\nbmake:false\n"
	run := func(path string, args ...string) {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = project
		output, err := cmd.CombinedOutput()
		if err != nil || string(output) != want {
			t.Fatalf("%v: %v\noutput %q, want %q", cmd.Args, err, output, want)
		}
	}
	for _, args := range [][]string{{"run", "runner.gb"}, {"run", "runner.gb"}, {"--disable-vm", "runner.gb"}} {
		run(bin, args...)
	}
	cache, err := filepath.Glob(filepath.Join(cacheRoot, "*", "*.gbc"))
	if err != nil || len(cache) == 0 {
		t.Fatalf("expected cached bytecode: %v, files %v", err, cache)
	}
	executable := filepath.Join(project, "overload-app")
	build := exec.Command(bin, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = project
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	run(executable)
}
