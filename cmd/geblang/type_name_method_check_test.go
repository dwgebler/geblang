package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestRun_MethodOnTypeNameOrTypeSelector_RejectedBeforeRunningOnBothRuntimes(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeCheckFiles(t, dir, map[string]string{
		"name.gb":     "import io;\nio.println(\"started\");\nio.println(int.toString());\n",
		"selector.gb": "import io;\nio.println(\"started\");\nany v = 1;\nio.println(v.type.toString());\n",
	})
	want := "Type has no method toString"

	for _, file := range []string{"name.gb", "selector.gb"} {
		for _, args := range [][]string{{"--disable-vm", file}, {file}, {"check", file}} {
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
}
