package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestClonedClassMetadataAcrossRuntimePaths(t *testing.T) {
	cacheRoot := isolatedBytecodeCache(t)
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	source, err := os.ReadFile("../../tests/reflect/clone_class_metadata.gb")
	if err != nil {
		t.Fatal(err)
	}
	donor, err := os.ReadFile("../../tests/reflect/clone_class_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(string(source), "verify(LocalBase());", "export func main(): void {\nverify(LocalBase());", 1)
	body = strings.Replace(body, `io.println("clone-metadata-ok");`, "io.println(\"clone-metadata-ok\");\n}", 1)
	for name, content := range map[string]string{
		"geblang.yaml":         "name: clone_metadata\n",
		"main.gb":              "module main;\n" + body,
		"clone_class_donor.gb": string(donor),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	run := func(label, executable string, args ...string) {
		t.Helper()
		cmd := exec.Command(executable, args...)
		cmd.Dir = dir
		got, err := cmd.CombinedOutput()
		if err != nil || string(got) != "clone-metadata-ok\n" {
			t.Fatalf("%s: %v\n%s", label, err, got)
		}
	}
	run("cold VM", bin, "main.gb")
	if _, err := os.Stat(cacheRoot); err != nil {
		t.Fatal(err)
	}
	run("cached VM", bin, "main.gb")
	run("evaluator", bin, "--disable-vm", "main.gb")
	out := filepath.Join(dir, "clone-probe")
	if got, err := exec.Command(bin, "build", "--entry", "main", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, got)
	}
	run("built binary", out)
}
