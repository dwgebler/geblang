package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportedModuleSemanticErrorsReportedOnEveryPath(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	broken := "module sem;\nexport func f(): int { return \"x\"; }\n"
	writeTree(t, dir, map[string]string{
		"sem.gb":            broken,
		"direct.gb":         "import io;\nio.println(\"ran\");\nimport sem;\nio.println(sem.f());\n",
		"lib/deep.gb":       "module lib.deep;\nexport func g(): int { int x = \"s\"; return x; }\n",
		"mid.gb":            "module mid;\nimport lib.deep;\nexport func h(): int { return deep.g(); }\n",
		"nested.gb":         "import io;\nio.println(\"ran\");\nfrom mid import h;\nio.println(h());\n",
		"lazy.gb":           "import io;\nfunc load(): void { import sem; io.println(sem.f()); }\nio.println(\"ran\");\nload();\n",
		"suite/sem.gb":      broken,
		"suite/use_test.gb": "import test;\nimport sem;\nclass UseTest extends test.Test {\n    @test\n    func one(): void { this.assertEquals(1, sem.f()); }\n}\n",
		"warn.gb":           "module warn;\nexport func f(): int { int z = 0; if (z == 1) { decimal d = 1 / 0; } return 1; }\n",
		"warned.gb":         "import io;\nimport warn;\nio.println(warn.f());\n",
		"proj/geblang.yaml": "name: proj\nversion: 0.1.0\nsource: src\n",
		"proj/src/sem.gb":   broken,
		"proj/src/app.gb":   "module app;\nimport sem;\nexport func main(list<string> args): int {\n    return sem.f();\n}\n",
		"compile.gb":        "module compile;\nexport func f(): int { return 1; }\nfunc stray(): void { break; }\n",
		"compile_lazy.gb":   "import io;\nfunc load(): void { import compile; io.println(compile.f()); }\nio.println(\"ran\");\nload();\n",
		"compile_direct.gb": "import io;\nimport compile;\nio.println(compile.f());\n",
	})
	exec1 := func(args ...string) (string, error) {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	fails := func(want string, args ...string) {
		t.Helper()
		text, err := exec1(args...)
		if err == nil || !strings.Contains(text, want) {
			t.Fatalf("%v: err %v, output %q, want %q", args, err, text, want)
		}
		if strings.Contains(text, "line 2:") || strings.Contains(text, "ran\n") {
			t.Fatalf("%v: unlocated error or program ran: %q", args, text)
		}
	}
	semWant := "sem.gb:2:31: cannot return string from f returning int"
	for _, prefix := range [][]string{{}, {}, {"--disable-vm"}} {
		fails(semWant, append(prefix, "direct.gb")...)
		fails(filepath.Join("lib", "deep.gb")+":2:32: cannot assign string to int x", append(prefix, "nested.gb")...)
		fails("module compile: compile.gb:3:22: break is only supported inside bytecode loops", append(prefix, "compile_direct.gb")...)
	}
	for _, runtime := range []string{"--runtime=vm", "--runtime=evaluator"} {
		fails(filepath.Join("suite", "sem.gb")+":2:31: cannot return string from f returning int", "test", runtime, "suite")
	}
	for _, prefix := range [][]string{{}, {}, {"--disable-vm"}} {
		text, err := exec1(append(prefix, "lazy.gb")...)
		if err == nil || !strings.HasPrefix(text, "ran\n") || !strings.Contains(text, "module sem: "+semWant) {
			t.Fatalf("%v: lazy import must run up to the import: err %v, output %q", prefix, err, text)
		}
	}
	if text, err := exec1("compile_lazy.gb"); err == nil || !strings.Contains(text, "module compile: compile.gb:3:22: break") {
		t.Fatalf("lazy compile error: err %v, output %q", err, text)
	}
	for i, prefix := range [][]string{{}, {}, {"--disable-vm"}} {
		text, err := exec1(append(prefix, "warned.gb")...)
		if err != nil || !strings.HasSuffix(text, "1\n") || (i == 0 && !strings.Contains(text, "warning: module warn: ")) {
			t.Fatalf("%v: a warning must not stop the program: err %v, output %q", prefix, err, text)
		}
	}
	binary := filepath.Join(dir, "proj-bin")
	fails(filepath.Join("proj", "src", "sem.gb")+":2:31: cannot return string from f returning int", "build", "--entry", "app", "--out", binary, filepath.Join(dir, "proj"))
	if _, err := os.Stat(binary); !os.IsNotExist(err) {
		t.Fatalf("build wrote a binary despite the error: %v", err)
	}
}

func TestImportedModuleSemanticErrorAfterCachedRun(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"sem.gb":  "module sem;\nexport func f(): int { return 2; }\n",
		"main.gb": "import io;\nimport sem;\nio.println(sem.f());\n",
	})
	for range 2 {
		cmd := exec.Command(bin, "main.gb")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil || string(out) != "2\n" {
			t.Fatalf("warm-up: err %v, output %q", err, out)
		}
	}
	writeTree(t, dir, map[string]string{"sem.gb": "module sem;\nexport func f(): int { return \"x\"; }\n"})
	for _, args := range [][]string{{"main.gb"}, {"main.gb"}, {"--disable-vm", "main.gb"}} {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "sem.gb:2:31: cannot return string from f returning int") || strings.Contains(string(out), "\n2\n") {
			t.Fatalf("%v: err %v, output %q", args, err, out)
		}
	}
}
