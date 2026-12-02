package lsp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestModuleMemberCompletionOffersExportedDestructuredNames(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	module := "module app.lib;\n\nexport const [a, b] = [1, 2];\nexport let {x} = {\"x\": 3};\nexport let p, q = [4, 5];\nlet [hidden, gone] = [6, 7];\n"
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
	for _, want := range []string{"a", "b", "x", "p", "q"} {
		if !got[want] {
			t.Errorf("%s should be offered: %v", want, got)
		}
	}
	for _, name := range []string{"hidden", "gone"} {
		if got[name] {
			t.Errorf("%s is not exported and must not be offered", name)
		}
	}
}
