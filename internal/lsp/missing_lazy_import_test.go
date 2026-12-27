package lsp

import (
	"path/filepath"
	"testing"
)

func TestEditor_ReportsAMissingImportInsideAFunction(t *testing.T) {
	s, _ := newTestServer()
	source := "func f(): void {\n    import nothere;\n}\nfunc g(): void {\n    try { import optional; } catch (Error e) { }\n}\n"

	diags := s.analyze(pathToURI(filepath.Join(t.TempDir(), "main.gb")), source)

	var lines []int
	for _, d := range diags {
		if d.Code == "import" && d.Severity == 1 {
			lines = append(lines, d.Range.Start.Line)
		}
	}
	if len(lines) != 1 || lines[0] != 1 {
		t.Fatalf("got %+v, want one import error on the second line", diags)
	}
}
