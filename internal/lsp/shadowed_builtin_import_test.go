package lsp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDiagnosticsNameTheFileAReservedBuiltinShadows(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "browser.gb"), []byte("module browser;\nexport func hi(): string { return \"hi\"; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, _ := newTestServer()
	main := filepath.Join(dir, "main.gb")
	want := "browser has no exported member hi (" + filepath.Join(dir, "browser.gb") + " is shadowed by the built-in browser module; rename it)"
	diags := s.analyze(pathToURI(main), "import browser;\nimport io;\nio.println(browser.hi());\n")
	for _, d := range diags {
		if d.Severity == 1 && d.Message == want && d.Range.Start.Line == 2 {
			return
		}
	}
	t.Fatalf("want %q on line 3, got %+v", want, diags)
}
