package check

import (
	"strings"
	"testing"
)

func TestCheckNativeOverload_VariadicProcessForms_AcceptedAndTyped(t *testing.T) {
	// Arrange
	src := "import process;\n" +
		"let r = process.run(\"echo\", \"a\", \"b\");\nstring out = r.stdout();\n" +
		"let p = process.start(\"echo\", \"x\");\nint code = p.wait();\n" +
		"let q = process.run(\"echo\", \"a\");\nq.nosuch();\n"

	// Act
	diags := narrowingDiagnostics(t, src)

	// Assert
	if len(diags) != 1 || !strings.Contains(diags[0], "process.Result has no method nosuch") {
		t.Fatalf("diagnostics %v, want only the process.Result nosuch error", diags)
	}
}

func TestCheckNativeOverload_RequestBuilderForm_StillTypedAsBuilder(t *testing.T) {
	// Arrange
	src := "import http;\nlet b = http.request(\"http://x/\");\nb.nosuch();\n" +
		"let r = http.request(\"GET\", \"http://x/\", null);\nint s = r.status();\n"

	// Act
	diags := narrowingDiagnostics(t, src)

	// Assert
	if len(diags) != 1 || !strings.Contains(diags[0], "http.Builder has no method nosuch") {
		t.Fatalf("diagnostics %v, want only the http.Builder nosuch error", diags)
	}
}
