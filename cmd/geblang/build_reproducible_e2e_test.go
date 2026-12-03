package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildIsReproducibleAcrossRuns(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	tree := map[string]string{"proj/geblang.yaml": "name: proj\nversion: 0.1.0\nsource: src\n"}
	app := "module app;\nimport io;\n"
	body := ""
	for i := range 12 {
		name := fmt.Sprintf("m%02d", i)
		tree["proj/src/"+name+".gb"] = fmt.Sprintf("module %s;\nexport func v(): int { return %d; }\n", name, i)
		app += "import " + name + ";\n"
		body += fmt.Sprintf("    total = total + %s.v();\n", name)
	}
	tree["proj/src/app.gb"] = app + "export func main(list<string> args): int {\n    int total = 0;\n" + body + "    io.println(\"${total}\");\n    return 0;\n}\n"
	writeTree(t, dir, tree)

	var first []byte
	for i := range 4 {
		out := filepath.Join(dir, fmt.Sprintf("bin%d", i))
		cmd := exec.Command(bin, "build", "--entry", "app", "--out", out, filepath.Join(dir, "proj"))
		cmd.Dir = dir
		if text, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %d: %v: %s", i, err, text)
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = data
			run, err := exec.Command(out).CombinedOutput()
			if err != nil || string(run) != "66\n" {
				t.Fatalf("built binary: err %v, output %q", err, run)
			}
			continue
		}
		if !bytes.Equal(first, data) {
			t.Fatalf("build %d differs from build 0", i)
		}
	}
}

func TestBuildReportsBrokenImportTheSameWayEveryRun(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	tree := map[string]string{
		"proj/geblang.yaml": "name: proj\nversion: 0.1.0\nsource: src\n",
		"proj/src/sem.gb":   "module sem;\nexport func f(): int { return \"x\"; }\n",
		"proj/src/app.gb":   "module app;\nimport sem;\nimport a1;\nimport z9;\nexport func main(list<string> args): int {\n    return sem.f() + a1.v() + z9.v();\n}\n",
		"proj/src/a1.gb":    "module a1;\nexport func v(): int { return 1; }\n",
		"proj/src/z9.gb":    "module z9;\nexport func v(): int { return 2; }\n",
	}
	writeTree(t, dir, tree)
	want := filepath.Join("proj", "src", "sem.gb") + ":2:31: cannot return string from f returning int"
	for i := range 8 {
		cmd := exec.Command(bin, "build", "--entry", "app", "--out", filepath.Join(dir, "out"), filepath.Join(dir, "proj"))
		cmd.Dir = dir
		text, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(text), want) {
			t.Fatalf("run %d: err %v, output %q, want %q", i, err, text, want)
		}
	}
}
