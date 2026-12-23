package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestCheck_ClassValueArgument_NamedAsTheRuntimeNamesIt(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	decl := "class Base {}\n\nfunc take(Base b): string {\n    return \"b\";\n}\n\n"
	writeCheckFiles(t, dir, map[string]string{
		"static.gb":  decl + "take(Base);\n",
		"runtime.gb": decl + "any cls = Base;\ntake(cls);\n",
	})
	want := "take expects Base for parameter 'b', got class"

	for _, args := range [][]string{{"check", "static.gb"}, {"runtime.gb"}, {"--disable-vm", "runtime.gb"}} {
		// Act
		cmd := exec.Command(bin, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()

		// Assert
		if err == nil || !strings.Contains(string(out), want+"\n") {
			t.Fatalf("%v: err %v, output %q", args, err, out)
		}
	}
}
