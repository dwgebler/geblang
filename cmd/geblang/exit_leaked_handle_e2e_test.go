package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A leaked transaction whose rollback fails at exit failed the program on the evaluator only.
func TestExitClosesLeakedHandlesBestEffortOnEveryPath(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	leak := "import db;\nlet conn = db.connect(\"sqlite::memory:\");\nconn.exec(\"create table t (id int)\");\nlet tx = conn.begin();\ntx.exec(\"insert into t values (1)\");\ntx.exec(\"rollback\");\n"
	writeTree(t, dir, map[string]string{
		"geblang.yaml":     "name: exitleak\nversion: 0.0.1\nsource: src\n",
		"src/app.gb":       "module app;\nimport io;\n" + strings.Replace(leak, "import db;\n", "import db;\nexport func main(list<string> args): int {\n", 1) + "io.println(\"done\");\nreturn 0;\n}\n",
		"src/script.gb":    leak + "import io;\nio.println(\"done\");\n",
		"src/leak_test.gb": leak + "import test;\nclass LeakTest extends test.Test {\n    @test\n    func runs(): void { this.assertTrue(true); }\n}\n",
	})
	src := filepath.Join(dir, "src")
	for _, args := range [][]string{{"script.gb"}, {"script.gb"}, {"--disable-vm", "script.gb"}, {"-m", "app"}, {"--disable-vm", "-m", "app"}} {
		cmd := exec.Command(bin, args...)
		cmd.Dir = src
		if out, err := cmd.CombinedOutput(); err != nil || string(out) != "done\n" {
			t.Fatalf("%v: err %v, output %q", args, err, out)
		}
	}
	for _, runtime := range []string{"vm", "evaluator"} {
		cmd := exec.Command(bin, "test", "--runtime="+runtime, "leak_test.gb")
		cmd.Dir = src
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "failed=0 passed=1") {
			t.Fatalf("test --runtime=%s: err %v, output %q", runtime, err, out)
		}
	}
	out := filepath.Join(dir, "exitleak")
	if output, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	if output, err := exec.Command(out).CombinedOutput(); err != nil || string(output) != "done\n" {
		t.Fatalf("built binary: err %v, output %q", err, output)
	}
}
