package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const precedenceApp = `module app;

import io;
import precmod;

func param(precmod.A & precmod.B | int x): string {
    return "ok";
}

export func main(list<string> args): int {
    any five = 5;
    io.println(param(five));
    io.println(precmod.take(5));
    precmod.Mixed m = 3;
    io.println(m);
    return 0;
}
`

// TestTypeOperatorPrecedenceOnEveryPath pins & binding tighter than | on the cached VM run and the built binary too.
func TestTypeOperatorPrecedenceOnEveryPath(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: precedence\nversion: 0.0.1\n",
		"app.gb":       precedenceApp,
		"precmod.gb":   "module precmod;\nexport interface A { func a(): int; }\nexport interface B { func b(): int; }\nexport func take(A & B | int x): string { return \"ok\"; }\nexport type Mixed = A & B | int;\n",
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
	want := "ok\nok\n3\n"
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
	out := filepath.Join(dir, "precedence")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	check("built binary", run(out))
}
