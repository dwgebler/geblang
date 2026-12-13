package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const reflectSignatureApp = `module app;

import io;
import reflect;
import sigs;

type IntFn = func(int x): int;

class Hooks<T> {
    ?func(T item, string s): void cb = null;
}

func takes(IntFn f, function(string s): bool g): ?callable(): void {
    return null;
}

export func main(list<string> args): int {
    for (p in reflect.parameters(takes)) {
        io.println(p["type"]);
    }
    io.println(reflect.returnType(takes));
    io.println(reflect.fields(Hooks)[0]["type"]);
    io.println(reflect.returnType(sigs.twice));
    return 0;
}
`

// TestReflectSignatureTypesOnEveryPath pins canonical signature rendering on the cached VM run and the built binary too.
func TestReflectSignatureTypesOnEveryPath(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: reflectsigs\nversion: 0.0.1\n",
		"app.gb":       reflectSignatureApp,
		"sigs.gb":      "module sigs;\nexport func twice(func(int n): int f): func(int value): int {\n    return f;\n}\n",
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(path string, args ...string) string {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	want := "func(int): int\nfunc(string): bool\n?func(): void\n?func(T, string): void\nfunc(int): int\n"
	check := func(name, got string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: got\n%s\nwant\n%s", name, got, want)
		}
	}

	// Act and Assert
	check("evaluator", run(bin, "--disable-vm", "-m", "app"))
	check("cold VM", run(bin, "-m", "app"))
	check("cached VM", run(bin, "-m", "app"))
	out := filepath.Join(dir, "reflectsigs")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	check("built binary", run(out))
}
