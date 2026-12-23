package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestRun_WrongTypedNestedFunctionCall_RejectedBeforeRunningOnBothRuntimes(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeCheckFiles(t, dir, map[string]string{
		"lib.gb": "module lib;\nexport func run(): void {\n    func take(string s): string {\n        return s;\n    }\n    take(1);\n}\n",
		"app.gb": "import io;\nimport lib;\nio.println(\"started\");\nlib.run();\n",
	})
	want := "take expects string for parameter 's', got int"

	for _, args := range [][]string{{"--disable-vm", "app.gb"}, {"app.gb"}, {"app.gb"}, {"check", "app.gb"}} {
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
