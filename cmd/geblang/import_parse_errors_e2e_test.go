package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, source := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestImportedModuleParseErrorsReportedOnEveryPath(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	brokenSignature := "module pedonor;\nexport func run(func(): void body): void { body(); }\n"
	brokenExpr := "module lib.bad;\nexport func g(): int { return 2 +; }\n"
	writeTree(t, dir, map[string]string{
		"pedonor.gb":           brokenSignature,
		"direct.gb":            "import io;\nio.println(\"ran\");\nimport pedonor;\npedonor.run(() => 1);\n",
		"lib/bad.gb":           brokenExpr,
		"mid.gb":               "module mid;\nimport lib.bad;\nexport func h(): int { return bad.g(); }\n",
		"nested.gb":            "import io;\nio.println(\"ran\");\nfrom mid import h;\nio.println(h());\n",
		"lazy.gb":              "import io;\nfunc load(): void { import lib.bad; io.println(bad.g()); }\nio.println(\"ran\");\nload();\n",
		"suite/helper.gb":      "module helper;\nexport func one(): int { return 1 +; }\n",
		"suite/helper_test.gb": "import test;\nimport helper;\nclass HelperTest extends test.Test {\n    @test\n    func one(): void { this.assertEquals(1, helper.one()); }\n}\n",
		"same/same.gb":         "module same;\nfunc secret(): int { return 1 +; }\n",
		"same/same_test.gb":    "module same;\nimport test;\nclass SameTest extends test.Test {\n    @test\n    func secretIsOne(): void { this.assertEquals(1, secret()); }\n}\n",
		"shared/geblang.yaml":  "name: shared\nversion: 0.1.0\nsource: src\n",
		"shared/src/util.gb":   "module shared.util;\nexport func g(): int { return 2 +; }\n",
		"app/geblang.yaml":     "name: app\nversion: 0.1.0\nsource: src\ndependencies:\n  shared: ../shared\n",
		"app/src/main.gb":      "import io;\nimport shared.util;\nio.println(util.g());\n",
		"proj/geblang.yaml":    "name: proj\nversion: 0.1.0\nsource: src\n",
		"proj/src/pedonor.gb":  brokenSignature,
		"proj/src/app.gb":      "module app;\nimport pedonor;\nexport func main(list<string> args): int {\n    pedonor.run(() => 1);\n    return 0;\n}\n",
	})
	run := func(want []string, args ...string) {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		text := string(out)
		if err == nil {
			t.Fatalf("%v succeeded: %q", args, text)
		}
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Fatalf("%v: output %q, want %q", args, text, w)
			}
		}
		if strings.Contains(text, "no matching overload") || strings.Contains(text, "ran\n") {
			t.Fatalf("%v: reported a downstream symptom or ran: %q", args, text)
		}
	}
	direct := []string{"pedonor.gb:2:21: expected next token to be IDENT, got (", "pedonor.gb:3:0: expected next token to be =, got EOF"}
	nested := []string{filepath.Join("lib", "bad.gb") + ":2:34: expected expression, got ;"}
	for _, prefix := range [][]string{{}, {}, {"--disable-vm"}} {
		run(direct, append(prefix, "direct.gb")...)
		run(nested, append(prefix, "nested.gb")...)
		run([]string{filepath.Join("shared", "src", "util.gb") + ":2:34: expected expression, got ;"}, append(prefix, filepath.Join("app", "src", "main.gb"))...)
	}
	for _, runtime := range []string{"--runtime=vm", "--runtime=evaluator"} {
		run([]string{filepath.Join("suite", "helper.gb") + ":2:36: expected expression, got ;"}, "test", runtime, "suite")
		run([]string{filepath.Join("same", "same.gb") + ":2:32: expected expression, got ;"}, "test", runtime, "same")
	}
	for _, prefix := range [][]string{{}, {"--disable-vm"}} {
		cmd := exec.Command(bin, append(prefix, "lazy.gb")...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		want := "parse module lib.bad: " + filepath.Join("lib", "bad.gb") + ":2:34: expected expression, got ;"
		if err == nil || !strings.Contains(string(out), want) {
			t.Fatalf("lazy %v: err %v, output %q, want %q", prefix, err, out, want)
		}
	}
	binary := filepath.Join(dir, "proj-bin")
	run([]string{filepath.Join("proj", "src", "pedonor.gb") + ":2:21: expected next token to be IDENT, got ("}, "build", "--entry", "app", "--out", binary, filepath.Join(dir, "proj"))
	if _, err := os.Stat(binary); !os.IsNotExist(err) {
		t.Fatalf("build wrote a binary despite the parse error: %v", err)
	}
}

func TestImportedModuleBrokenAfterCachedRun(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"bad.gb":  "module bad;\nexport func g(): int { return 2; }\n",
		"main.gb": "import io;\nimport bad;\nio.println(bad.g());\n",
	})
	for _, args := range [][]string{{"main.gb"}, {"main.gb"}} {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil || string(out) != "2\n" {
			t.Fatalf("warm-up: err %v, output %q", err, out)
		}
	}
	writeTree(t, dir, map[string]string{"bad.gb": "module bad;\nexport func g(): int { return 2 +; }\n"})
	for _, args := range [][]string{{"main.gb"}, {"main.gb"}, {"--disable-vm", "main.gb"}} {
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), "bad.gb:2:34: expected expression, got ;") || strings.Contains(string(out), "\n2\n") {
			t.Fatalf("%v: err %v, output %q", args, err, out)
		}
	}
}
