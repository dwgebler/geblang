package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestInterfaceUseBeforeDeclarationAcrossCachedAndBuiltPaths(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	cacheHome := t.TempDir()
	for name, source := range map[string]string{
		"geblang.yaml": "name: iface_order\nversion: 0.0.0\n",
		"shapes.gb": `module shapes;
func attempt(any f): string {
    try {
        return "${f()}";
    } catch (RuntimeError e) {
        return e.message;
    }
}
func read(): any { return "${Shape} ${Shape.type}"; }
string early = attempt(read);
export interface Shape {
    func area(): int;
}
export func results(): list<string> { return [early, attempt(read)]; }
`,
		"app.gb": `module app;
import io;
import shapes;
export func main(): void {
    io.println(shapes.results());
}
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := "[\"\\\"Shape\\\" is not declared\", \"<interface Shape> Shape\"]\n"
	run := func(executable string, args ...string) {
		t.Helper()
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "XDG_CACHE_HOME="+cacheHome)
		output, err := cmd.CombinedOutput()
		if err != nil || string(output) != want {
			t.Fatalf("%v: %v\n%s", cmd.Args, err, output)
		}
	}

	// Act and Assert
	for _, args := range [][]string{{"run", "-m", "app"}, {"run", "-m", "app"}, {"--disable-vm", "-m", "app"}} {
		run(bin, args...)
	}
	executable := filepath.Join(dir, "iface-order")
	build := exec.Command(bin, "build", "--entry", "app", "--out", executable, ".")
	build.Dir = dir
	build.Env = append(os.Environ(), "XDG_CACHE_HOME="+cacheHome)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	for _, name := range []string{"shapes.gb", "app.gb"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	run(executable)
}
