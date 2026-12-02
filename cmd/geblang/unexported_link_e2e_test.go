package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtendingUnexportedClassFailsOnEveryPath(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) (string, error) {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	write("donor.gb", "module donor;\nexport class Base { func name(): string { return \"base\"; } }\n")
	write("main.gb", "import io;\nimport donor;\nclass C extends donor.Base {}\nio.println(C().name());\n")
	if out, err := run("run", "main.gb"); err != nil || strings.TrimSpace(out) != "base" {
		t.Fatalf("exported parent: %v\n%s", err, out)
	}
	// The cached main chunk skips static analysis, so the VM's own check must reject it.
	write("donor.gb", "module donor;\nclass Base { func name(): string { return \"base\"; } }\n")
	const want = `parent class "donor.Base" is not declared`
	for _, args := range [][]string{{"run", "main.gb"}, {"--disable-vm", "main.gb"}, {"check", "main.gb"}} {
		if out, err := run(args...); err == nil || !strings.Contains(out, want) {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	if _, err := run("cache", "clean"); err != nil {
		t.Fatal(err)
	}
	if out, err := run("run", "main.gb"); err == nil || !strings.Contains(out, want) {
		t.Fatalf("uncached run: %v\n%s", err, out)
	}
}
