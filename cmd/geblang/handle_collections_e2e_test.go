package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const handleDonorModule = `module donor;
import io;
import io as fsx;
export func openIt(string path): fsx.FileHandle {
    return io.open(path, "r");
}
export class Pool {
    list<io.FileHandle> items = [];
    func add(io.FileHandle handle): Pool {
        this.items.push(handle);
        return this;
    }
    func size(): int { return this.items.length(); }
}
`

func TestCheck_CrossModuleHandleReturnIntoInt_IsReported(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml":  "name: handlecheck\nversion: 0.0.1\n",
		"donor.gb":      handleDonorModule,
		"aliased.gb":    "module aliased;\nimport donor;\nimport net;\nexport func main(list<string> args): int {\n    int n = donor.openIt(\"/etc/hostname\");\n    net.SocketHandle s = donor.openIt(\"/etc/hostname\");\n    return 0;\n}\n",
		"fromimport.gb": "module fromimport;\nfrom donor import openIt;\nexport func main(list<string> args): int {\n    string s = openIt(\"/etc/hostname\");\n    return 0;\n}\n",
		"valid.gb":      "module valid;\nimport donor;\nimport io;\nexport func main(list<string> args): int {\n    io.FileHandle h = donor.openIt(\"/etc/hostname\");\n    any loose = donor.openIt(\"/etc/hostname\");\n    io.close(h);\n    return 0;\n}\n",
	})
	check := func(file string) (string, error) {
		out, err := exec.Command(bin, "check", filepath.Join(dir, file)).CombinedOutput()
		return string(out), err
	}

	// Act
	aliased, aliasedErr := check("aliased.gb")
	fromImport, fromErr := check("fromimport.gb")
	valid, validErr := check("valid.gb")

	// Assert
	if aliasedErr == nil || !strings.Contains(aliased, "cannot assign io.FileHandle to int n") || !strings.Contains(aliased, "cannot assign io.FileHandle to net.SocketHandle s") {
		t.Fatalf("aliased import: err=%v\n%s", aliasedErr, aliased)
	}
	if fromErr == nil || !strings.Contains(fromImport, "cannot assign io.FileHandle to string s") {
		t.Fatalf("from import: err=%v\n%s", fromErr, fromImport)
	}
	if validErr != nil {
		t.Fatalf("valid program rejected: %v\n%s", validErr, valid)
	}
}

func TestHandleCollections_AcrossCachedAndBuiltPaths_AcceptHandles(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: handlecollections\nversion: 0.0.1\n",
		"donor.gb":     handleDonorModule,
		"app.gb": `module app;
import io;
import donor;
func variadic(io.FileHandle ...hs): int { return hs.length(); }
func either(int|io.FileHandle v): string { return "${typeof(v)}"; }
export func main(list<string> args): int {
    let h = donor.openIt("/etc/hostname");
    list<io.FileHandle> xs = [h];
    dict<string, io.FileHandle> named = {"a": h};
    io.println("${donor.Pool().add(h).add(h).size()} ${xs.length()} ${named.length()}");
    io.println("${variadic(h, h)} ${either(h)} ${[h] instanceof list<io.FileHandle>}");
    io.close(h);
    return 0;
}
`,
	})
	run := func(path string, args ...string) string {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %s %v: %v\n%s", path, args, err, out)
		}
		return string(out)
	}
	out := filepath.Join(dir, "handlecollections")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}

	// Act
	results := map[string]string{
		"cold VM":      run(bin, "-m", "app"),
		"cached VM":    run(bin, "-m", "app"),
		"evaluator":    run(bin, "--disable-vm", "-m", "app"),
		"built binary": run(out),
	}

	// Assert
	want := "2 1 1\n2 FileHandle true\n"
	for lane, got := range results {
		if got != want {
			t.Fatalf("%s: got %q, want %q", lane, got, want)
		}
	}
}
