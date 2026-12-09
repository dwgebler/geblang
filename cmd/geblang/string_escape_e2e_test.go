package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStringEscapes_AcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	write := func(rel, content string) {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("geblang.yaml", "name: app\nversion: 0.0.0\n")
	write("sedonor.gb", "module sedonor;\nexport const string ESC = \"\\e\";\n")
	write("app.gb", `module app;
import io;
import sedonor;
export func main(): int {
    int x = 7;
    io.println(sedonor.ESC.codePointAt(0));
    io.println("\0".codePointAt(0));
    io.println("lit \${x} and ${x}");
    return 0;
}
`)
	want := "27\n0\nlit ${x} and 7\n"

	for i := 0; i < 2; i++ {
		run := exec.Command(bin, "run", "app.gb")
		run.Dir = dir
		out, err := run.CombinedOutput()
		if err != nil || string(out) != want {
			t.Fatalf("run %d: %v\n%q, want %q", i, err, out, want)
		}
	}
	built := filepath.Join(dir, "out", "app")
	build := exec.Command(bin, "build", "--entry", "app", "--out", built, ".")
	build.Dir = dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("geblang build: %v\n%s", err, out)
	}
	run := exec.Command(built)
	run.Dir = t.TempDir()
	out, err := run.CombinedOutput()

	if err != nil || string(out) != want {
		t.Fatalf("built binary: %v\n%q, want %q", err, out, want)
	}
}

func TestStringUnknownEscape_FailsRunCheckAndBuild(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "geblang.yaml"), []byte("name: app\nversion: 0.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	source := "module app;\nimport io;\nexport func main(): int {\n    io.println(\"\\x1b\");\n    return 0;\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "app.gb"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	want := `unknown escape "\x"`

	for _, args := range [][]string{{"run", "app.gb"}, {"run", "--disable-vm", "app.gb"}, {"check", "app.gb"}, {"build", "--entry", "app", "--out", filepath.Join(dir, "out", "app"), "."}} {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()

		if err == nil || !strings.Contains(string(out), want) {
			t.Fatalf("%v: err=%v, output %q, want failure containing %q", args, err, out, want)
		}
	}
}
