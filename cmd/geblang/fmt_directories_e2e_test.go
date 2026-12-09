package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const unformattedModule = "module %s;\nexport func two():int{return 2;}\n"

func writeNestedProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml":                  "name: nest\nversion: 0.0.0\nsource: src\n",
		"src/main.gb":                   "module main;\nimport io;\nimport app.models.deep.user;\n\nexport func main(): int {\n    io.println(user.two());\n    return 0;\n}\n",
		"src/app/models/deep/user.gb":   strings.Replace(unformattedModule, "%s", "app.models.deep.user", 1),
		"src/app/util.gb":               strings.Replace(unformattedModule, "%s", "app.util", 1),
		"vendor/dep/init.gb":            "module dep;\nexport func broken(): int { return \"x\"; }\n",
		".hidden/stray.gb":              "module stray;\nexport func broken(): int { return \"x\"; }\n",
		"src/.generated/stray.gb":       "module stray;\nexport func broken(): int { return \"x\"; }\n",
		"src/app/models/deep/notes.txt": "not geblang\n",
	}
	for rel, content := range files {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func runIn(dir, bin string, args ...string) (string, int) {
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return string(out), exit.ExitCode()
	}
	return string(out), 0
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestFmt_DirectoryFormatsEveryDepthAndSkipsVendorAndHidden(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := writeNestedProject(t)
	vendored := readFile(t, filepath.Join(dir, "vendor/dep/init.gb"))

	listed, code := runIn(dir, bin, "fmt", "--check", ".")

	want := "src/app/models/deep/user.gb\nsrc/app/util.gb\n"
	if code != 1 || listed != want {
		t.Fatalf("fmt --check: exit %d, %q, want exit 1 and %q", code, listed, want)
	}
	if got := readFile(t, filepath.Join(dir, "src/app/util.gb")); got != strings.Replace(unformattedModule, "%s", "app.util", 1) {
		t.Fatalf("--check changed a file: %q", got)
	}

	if out, code := runIn(dir, bin, "fmt", "src/"); code != 0 || out != "" {
		t.Fatalf("fmt src/: exit %d %q", code, out)
	}
	if out, code := runIn(dir, bin, "fmt", "--check", "."); code != 0 || out != "" {
		t.Fatalf("fmt --check after formatting: exit %d %q", code, out)
	}
	if got := readFile(t, filepath.Join(dir, "src/app/models/deep/user.gb")); !strings.Contains(got, "export func two(): int {\n    return 2;\n}") {
		t.Fatalf("nested file not formatted: %q", got)
	}
	if got := readFile(t, filepath.Join(dir, "vendor/dep/init.gb")); got != vendored {
		t.Fatalf("vendor file changed: %q", got)
	}
	if out, _ := runIn(dir, bin, "run", "src/main.gb"); out != "2\n" {
		t.Fatalf("formatted project run: %q", out)
	}
}

func TestFmt_ExplicitPathsAndFlags(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := writeNestedProject(t)

	if out, code := runIn(dir, bin, "fmt", "--check", "vendor"); code != 1 || out != "vendor/dep/init.gb\n" {
		t.Fatalf("explicit vendor dir: exit %d %q", code, out)
	}
	if out, code := runIn(dir, bin, "fmt", "--check", ".hidden/stray.gb"); code != 1 || out != ".hidden/stray.gb\n" {
		t.Fatalf("explicit hidden file: exit %d %q", code, out)
	}
	if out, code := runIn(dir, bin, "fmt", "--chek", "src"); code != 2 || !strings.Contains(out, "unknown option --chek") {
		t.Fatalf("unknown flag: exit %d %q", code, out)
	}
	if _, code := runIn(dir, bin, "fmt", "--check", "--stdin"); code != 2 {
		t.Fatalf("--check with --stdin: exit %d, want 2", code)
	}
}

func TestCheck_DirectoryWalkSkipsVendorAndHidden(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := writeNestedProject(t)

	out, code := runIn(dir, bin, "check", ".")

	if code != 0 || !strings.Contains(out, "checked 3 file(s)") {
		t.Fatalf("check .: exit %d %q", code, out)
	}
	if out, code := runIn(dir, bin, "check", ".hidden"); code != 1 || !strings.Contains(out, "stray.gb") {
		t.Fatalf("explicit hidden dir not checked: exit %d %q", code, out)
	}
}
