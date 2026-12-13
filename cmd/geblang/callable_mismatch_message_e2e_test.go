package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const mismatchApp = `module app;

import io;
import sigmod;

func apply(func(int): int f): int {
    return f(1);
}

func wrap(func(): int fn): func(): int {
    return fn;
}

class K {
    @wrap
    func f(): int {
        return 7;
    }
}

export func main(list<string> args): int {
    any imported = sigmod.label;
    try {
        apply(imported);
    } catch (TypeError e) {
        io.println(e.message);
    }
    io.println(K().f());
    return 0;
}
`

// TestCallableMismatchMessagesOnEveryPath pins signature-named mismatch messages on the cached VM run and the built binary too.
func TestCallableMismatchMessagesOnEveryPath(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: mismatch\nversion: 0.0.1\n",
		"app.gb":       mismatchApp,
		"sigmod.gb":    "module sigmod;\nexport func label(string s): int { return s.length(); }\n",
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
	want := "apply expects func(int): int for parameter 'f', got func(string): int\n7\n"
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
	out := filepath.Join(dir, "mismatch")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	check("built binary", run(out))
}
