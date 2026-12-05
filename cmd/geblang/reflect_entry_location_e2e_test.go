package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestReflectLocationNamesDeclaredEntryModuleEverywhere(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: locapp\nversion: 1.0.0\n",
		"helper.gb": `module helper;
import reflect;

export func moduleOf(any target): string {
    return reflect.location(target)["module"];
}
`,
		"app.gb": `module app;
import io;
import reflect;
import helper;

class Box {
    func size(): int { return 1; }
    static func make(): Box { return Box(); }
}

interface Shape {
    func area(): int;
}

func plain(): int { return 0; }

export func main(): int {
    io.println(reflect.location(Box));
    io.println([reflect.location(Box())["module"], reflect.location(plain)["module"], reflect.location(Shape)["module"]]);
    io.println([reflect.location(Box().size)["module"], reflect.location(Box.make)["module"], reflect.location(reflect.method(Box, "size"))["module"]]);
    io.println([helper.moduleOf(Box), helper.moduleOf(plain), helper.moduleOf(Shape), helper.moduleOf(Box())]);
    return 0;
}
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := `{"column": 1, "line": 6, "module": "app"}` + "\n" +
		`["app", "app", "app"]` + "\n" +
		`["app", "app", "app"]` + "\n" +
		`["app", "app", "app", "app"]` + "\n"
	run := func(label string, name string, args ...string) {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		got, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", label, err, got)
		}
		if string(got) != want {
			t.Fatalf("%s: got %q, want %q", label, got, want)
		}
	}
	run("vm", bin, "run", "app.gb")
	run("vm cached", bin, "run", "app.gb")
	run("evaluator", bin, "run", "--disable-vm", "app.gb")
	out := filepath.Join(dir, "out", "locapp")
	if buildOut, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("geblang build: %v\n%s", err, buildOut)
	}
	run("built binary", out)
}
