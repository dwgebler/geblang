package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const genericFieldInitApp = `module app;

import io;
import holder;

class Base<T> {
    func ident = (T item) => item;
    bool seeded = 5 instanceof T;
}

class Local extends holder.Holder<string> {}

func attempt(func f, any arg): string {
    try {
        return "${f(arg)}";
    } catch (TypeError e) {
        return e.message;
    }
}

export func main(list<string> args): int {
    io.println(attempt(Base<int>().ident, "bad"));
    io.println(Base<string>().seeded);
    io.println(Local().seeded);
    io.println(attempt(holder.Holder<int>().ident, "bad"));
    return 0;
}
`

// TestGenericFieldInitializerBindingsOnEveryPath pins field initializers seeing instance type bindings on the cached and built paths too.
func TestGenericFieldInitializerBindingsOnEveryPath(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: genericfieldinit\nversion: 0.0.1\n",
		"app.gb":       genericFieldInitApp,
		"holder.gb":    "module holder;\nexport class Holder<T> {\n    func ident = (T item) => item;\n    bool seeded = 5 instanceof T;\n}\n",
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
	want := "<closure> expects int for parameter 'item', got string\nfalse\nfalse\n<closure> expects int for parameter 'item', got string\n"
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
	out := filepath.Join(dir, "genericfieldinit")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	check("built binary", run(out))
}
