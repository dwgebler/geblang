package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const groupedTypeApp = `module app;

import io;
import fnalias;

type IntFn = func(int): int;

class Holder {
    IntFn | string value = "s";
}

func direct((func(int): int) | string op): string {
    return op instanceof string ? op : "fn";
}

export func main(list<string> args): int {
    any bad = true;
    io.println(direct((int n) => n));
    io.println(fnalias.take("x"));
    Holder h = Holder();
    h.value = (int n) => n;
    io.println(h.value instanceof string);
    list<IntFn | int> xs = [1];
    xs.push((int n) => n);
    io.println(xs.length());
    try {
        direct(bad);
    } catch (TypeError e) {
        io.println(e.message);
    }
    return 0;
}
`

// TestGroupedTypesOnEveryPath pins grouped and aliased callable unions on the cached VM run and the built binary too.
func TestGroupedTypesOnEveryPath(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: groupedtypes\nversion: 0.0.1\n",
		"app.gb":       groupedTypeApp,
		"fnalias.gb":   "module fnalias;\nexport type IntFn = func(int): int;\nexport func take(IntFn | string op): string {\n    return op instanceof string ? op : \"fn\";\n}\n",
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
	want := "fn\nx\nfalse\n2\ndirect expects (func(int): int) | string for parameter 'op', got bool\n"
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
	out := filepath.Join(dir, "groupedtypes")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	check("built binary", run(out))
}
