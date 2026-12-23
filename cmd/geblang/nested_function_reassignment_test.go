package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestRun_NestedFunctionReassignment_RejectedBeforeRunningOnBothRuntimes(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeCheckFiles(t, dir, map[string]string{
		"app.gb": "import io;\nio.println(\"started\");\nfunc outer(): int {\n    func f(): int {\n        return 1;\n    }\n    if (false) {\n        f = func(): int {\n            return 2;\n        };\n    }\n    return f();\n}\nio.println(outer());\n",
	})
	want := `cannot assign to constant "f"`

	for _, args := range [][]string{{"--disable-vm", "app.gb"}, {"app.gb"}, {"check", "app.gb"}} {
		// Act
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()

		// Assert
		if err == nil || !strings.Contains(string(out), want) || strings.Contains(string(out), "started") {
			t.Fatalf("%v: err %v, output %q", args, err, out)
		}
	}
}
