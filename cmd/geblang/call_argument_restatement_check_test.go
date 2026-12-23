package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestCheck_WrongCallResultArgumentInReturn_ReportedOnce(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeCheckFiles(t, dir, map[string]string{
		"app.gb": "class C {\n    func ri(): int {\n        return 1;\n    }\n}\n\nfunc take(string s): string {\n    return s;\n}\n\nfunc run(C c): string {\n    return take(c.ri());\n}\n",
	})
	want := "app.gb:12:17: error[semantic]: take expects string for parameter 's', got int\n"

	// Act
	cmd := exec.Command(bin, "check", "app.gb")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()

	// Assert
	if err == nil || !strings.HasSuffix(string(out), want) || strings.Count(string(out), "error[") != 1 {
		t.Fatalf("err %v, output %q", err, out)
	}
}
