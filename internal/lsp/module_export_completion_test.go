package lsp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestModuleMemberCompletionFollowsExportNotNaming(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	module := "module app.lib;\n\nfunc helper(): int {\n    return 1;\n}\n\nexport func _raw(): int {\n    return 2;\n}\n\nexport func shown(): int {\n    return 3;\n}\n\nclass Session {\n}\n\nconst LIMIT = 5;\n"
	if err := os.WriteFile(filepath.Join(dir, "lib.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	s, uri := moduleTestServer(t, root, "import app.lib;\n\nfunc main(): void {\n    lib.\n}\n")
	items := s.completions(CompletionParams{
		TextDocumentPositionParams: TextDocumentPositionParams{
			TextDocument: TextDocumentIdentifier{URI: uri},
			Position:     Position{Line: 3, Character: 8},
		},
	})
	got := map[string]bool{}
	for _, item := range items {
		got[item.Label] = true
	}
	for _, want := range []string{"shown", "_raw", "Session"} {
		if !got[want] {
			t.Errorf("%s should be offered: %v", want, got)
		}
	}
	for _, hidden := range []string{"helper", "LIMIT"} {
		if got[hidden] {
			t.Errorf("%s is not exported and must not be offered", hidden)
		}
	}
}
