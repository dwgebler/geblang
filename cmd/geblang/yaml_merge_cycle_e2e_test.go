package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestYAMLMergeCycleIsCatchableAcrossCachedAndBuiltPaths(t *testing.T) {
	// Arrange
	isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: yamlcycle\nversion: 0.0.1\n",
		"app.gb": `module app;
import io;
import yaml;
export func main(list<string> args): int {
    for (string doc in ["x: &x\n  a: 1\n  <<: *x\n", "x: &x\n  a: 1\n  <<: [*x]\n"]) {
        try { yaml.parse(doc); } catch (ParseError e) { io.println(e.message); }
    }
    io.println("after");
    return 0;
}
`,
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
	want := "yaml: line 3: a merge key refers to a mapping that contains it\nyaml: line 3: a merge key refers to a mapping that contains it\nafter\n"
	out := filepath.Join(dir, "yamlcycle")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}

	// Act
	got := map[string]string{
		"cold VM":      run(bin, "app.gb"),
		"cached VM":    run(bin, "app.gb"),
		"evaluator":    run(bin, "--disable-vm", "app.gb"),
		"built binary": run(out),
	}

	// Assert
	for name, output := range got {
		if output != want {
			t.Fatalf("%s: got %q, want %q", name, output, want)
		}
	}
}
