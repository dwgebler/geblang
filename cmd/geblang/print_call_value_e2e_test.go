package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const printCallValueApp = `module app;

import io;
import printer;

func returnsPrint(string x) {
    return io.println(x);
}

export func main(list<string> args): int {
    let line = (string x) => io.println(x);
    for (int i in range(1, 2)) {
        line("line ${i}");
        printer.say("say ${i}");
    }
    io.println(returnsPrint("first"));
    io.println(returnsPrint("second"));
    return 0;
}
`

// TestPrintCallValuesOnEveryPath pins the print-call value fix on the cached and built paths too.
func TestPrintCallValuesOnEveryPath(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: printvalue\nversion: 0.0.1\n",
		"app.gb":       printCallValueApp,
		"printer.gb":   "module printer;\nimport io;\nexport let say = (string x) => io.print(\"${x}\\n\");\n",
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
	want := "line 1\nsay 1\nline 2\nsay 2\nfirst\nnull\nsecond\nnull\n"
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
	out := filepath.Join(dir, "printvalue")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}
	check("built binary", run(out))
}
