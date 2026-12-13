package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInferredArrowBodyRejectedStaticallyOnBothBackends(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	write := func(name, source string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("lib.gb", "module lib;\nimport io;\nexport func run(): void {\n    io.println(\"lib side effect\");\n    io.println([1].map((n) => n.upper()));\n}\n")
	cases := map[string]string{
		"single":   write("single.gb", "import io;\nio.println(\"side effect\");\nio.println([1].map((n) => n.upper()));\n"),
		"imported": write("main.gb", "import lib;\nlib.run();\n"),
	}
	for label, path := range cases {
		for run := 0; run < 2; run++ {
			vm, eval, vmErr, evalErr := runBothBackends(t, bin, path)
			if vmErr == nil || evalErr == nil {
				t.Fatalf("%s run %d accepted: vm=%q eval=%q", label, run, vm, eval)
			}
			if vm != eval || !strings.Contains(vm, "int has no method upper") || strings.Contains(vm, "side effect") {
				t.Fatalf("%s run %d:\nVM:   %q\neval: %q", label, run, vm, eval)
			}
		}
	}

	testFile := write("bad_test.gb", "import test;\n\nclass BadTest extends test.Test {\n    func testIt(): void { this.assertEqual([\"1\"], [1].map((n) => n.upper())); }\n}\n")
	for _, runtime := range []string{"vm", "evaluator"} {
		out, err := exec.Command(bin, "test", "--runtime="+runtime, testFile).CombinedOutput()
		if err == nil || !strings.Contains(string(out), "int has no method upper") {
			t.Fatalf("test --runtime=%s: err=%v\n%s", runtime, err, out)
		}
	}

	good := write("good.gb", "import io;\nio.println([\"a\", \"b\"].map((s) => s.upper()));\nio.println([1, 2].reduce((acc, n) => acc + n.toString(), \"\"));\n")
	vm, eval, vmErr, evalErr := runBothBackends(t, bin, good)
	assertParitySuccess(t, "good", vm, eval, vmErr, evalErr)
	if vm != "[\"A\", \"B\"]\n12\n" {
		t.Fatalf("good output %q", vm)
	}
}
