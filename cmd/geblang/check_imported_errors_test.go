package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckImportedModules_ReportErrorsThatARunLeaves(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"deep.gb": "module deep;\nclass A { }\nexport func f(): any {\n    let a = A();\n    return a.wrong;\n}\nclass B {\n    func g(): any { return this.maybe; }\n}\n",
		"lib.gb":  "module lib;\nimport db;\nimport deep;\nexport func close(): void { db.Connection.close(); }\nexport func f(): any { return deep.f(); }\n",
		"main.gb": "import io;\nimport lib;\nio.println(lib.f != null);\n",
	}
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bin := buildGeblangBinary(t, false)
	main := filepath.Join(dir, "main.gb")

	for _, flags := range [][]string{nil, {"--no-lint"}} {
		out, err := exec.Command(bin, append(append([]string{"check"}, flags...), main)...).CombinedOutput()

		if err == nil {
			t.Errorf("check %v passed: %s", flags, out)
		}
		for _, want := range []string{"deep.gb:5:14: error[semantic]: A has no field wrong", "lib.gb:4:43: error[semantic]: db.Connection has no method close"} {
			if strings.Count(string(out), want) != 1 {
				t.Errorf("check %v: want %q once in:\n%s", flags, want, out)
			}
		}
		if strings.Contains(string(out), "maybe") {
			t.Errorf("check %v reported a warning of an imported module:\n%s", flags, out)
		}
	}

	for _, flags := range [][]string{nil, {"--disable-vm"}} {
		out, err := exec.Command(bin, append(flags, main)...).CombinedOutput()

		if err != nil || string(out) != "true\n" {
			t.Errorf("run %v: %v %q", flags, err, out)
		}
	}
}
