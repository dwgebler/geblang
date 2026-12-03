package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuiltinTypeNameDeclarationsRejectedOnEveryPath(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	files := map[string]string{
		"geblang.yaml": "name: builtinnames\nversion: 0.0.1\n",
		"donor.gb":     "module donor;\nexport type string = decimal;\nexport func label(int x): string { return \"x\"; }\n",
		"app.gb":       "module app;\nimport io;\nimport donor;\nexport func main(list<string> args): int {\n    io.println(donor.label(1));\n    return 0;\n}\n",
		"local.gb":     "import io;\nfunc id<int>(any v): any { return v as int; }\nio.println(id<bool>(1));\n",
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fail := func(want string, args ...string) {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), want) {
			t.Fatalf("%v: err %v, output %q, want %q", args, err, out, want)
		}
	}
	module := `2:13: cannot use built-in type name "string" as a type alias name`
	local := `2:9: cannot use built-in type name "int" as a type parameter name`
	for _, args := range [][]string{{"-m", "app"}, {"-m", "app"}, {"--disable-vm", "-m", "app"}} {
		fail(module, args...)
	}
	for _, args := range [][]string{{"local.gb"}, {"local.gb"}, {"--disable-vm", "local.gb"}} {
		fail(local, args...)
	}
	fail(`local.gb:2:9: error[parse]: cannot use built-in type name "int"`, "check", "local.gb")
	fail(`donor.gb:2:13: error[parse]: cannot use built-in type name "string"`, "check", "donor.gb")
	out := filepath.Join(dir, "builtinnames")
	if output, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err == nil || !strings.Contains(string(output), "donor.gb:"+module) {
		t.Fatalf("build: err %v, output %q, want %q", err, output, "donor.gb:"+module)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("build wrote a binary despite the parse error: %v", err)
	}
}
