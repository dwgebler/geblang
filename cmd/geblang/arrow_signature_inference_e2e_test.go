package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestArrowInferenceFromSignatureTypesStaysWithinTheModule(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	write := func(name, source string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("lib.gb", "module lib;\n\nexport func twice(int a, func(int): int f): int {\n    return f(f(a));\n}\n\nexport func four(): int {\n    return twice(1, (n) => n * 2);\n}\n")
	imported := write("imported.gb", "import io;\nimport lib;\n\nio.println(lib.twice(1, (n) => n + 1));\n")
	typed := write("typed.gb", "import io;\nimport lib;\n\nio.println(lib.twice(1, (int n) => n + 1));\nio.println(lib.four());\n")

	for run := 0; run < 2; run++ {
		vm, eval, vmErr, evalErr := runBothBackends(t, bin, imported)
		if vmErr == nil || evalErr == nil || vm != eval || !strings.Contains(vm, "arrow parameter n needs a type here") {
			t.Fatalf("imported callee run %d:\nVM:   %v %q\neval: %v %q", run, vmErr, vm, evalErr, eval)
		}
		vm, eval, vmErr, evalErr = runBothBackends(t, bin, typed)
		assertParitySuccess(t, "typed", vm, eval, vmErr, evalErr)
		if vm != "3\n4\n" {
			t.Fatalf("typed run %d output %q", run, vm)
		}
	}
	out, err := exec.Command(bin, "check", imported).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "arrow parameter n needs a type here") {
		t.Fatalf("check imported: err=%v\n%s", err, out)
	}
}
