package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hoverAt(t *testing.T, s *server, uri string, line, char int) string {
	t.Helper()
	result := s.hover(TextDocumentPositionParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Position:     Position{Line: line, Character: char},
	})
	hov, ok := result.(HoverResult)
	if !ok {
		t.Fatalf("expected HoverResult at %d:%d, got %T", line, char, result)
	}
	return hov.Contents.Value
}

func TestHover_SignatureTypes_RenderCanonically(t *testing.T) {
	// Arrange
	root := t.TempDir()
	lib := "module sigs;\n\nexport func twice(func(int n): int f): ?function(int value): int {\n    return f;\n}\n"
	if err := os.WriteFile(filepath.Join(root, "sigs.gb"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	source := strings.Join([]string{
		"import sigs;",
		"type Check = func(string text): bool;",
		"func apply(int n, callable(int x): int f): func(): void {",
		"    return () => null;",
		"}",
		"sigs.twice((int n) => n);",
	}, "\n") + "\n"
	s, uri := moduleTestServer(t, root, source)

	// Act
	local := hoverAt(t, s, uri, 2, 6)
	alias := hoverAt(t, s, uri, 1, 6)
	imported := hoverAt(t, s, uri, 5, 7)

	// Assert
	if !strings.Contains(local, "func apply(n: int, f: func(int): int): func(): void") {
		t.Fatalf("local hover = %q", local)
	}
	if !strings.Contains(alias, "type Check = func(string): bool") {
		t.Fatalf("alias hover = %q", alias)
	}
	if !strings.Contains(imported, "func twice(f: func(int): int): ?func(int): int") {
		t.Fatalf("imported hover = %q", imported)
	}
}
