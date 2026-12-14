package lsp

import (
	"strings"
	"testing"
)

func TestHover_NetDial_ShowsTheConnectionDict(t *testing.T) {
	// Arrange
	root, _ := writeModuleFixture(t)
	source := "import net;\n\nfunc main(): void {\n    net.dial(\"127.0.0.1\", 1);\n}\n"
	s, uri := moduleTestServer(t, root, source)

	// Act
	result := s.hover(TextDocumentPositionParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Position:     Position{Line: 3, Character: 9},
	})

	// Assert
	hov, ok := result.(HoverResult)
	if !ok {
		t.Fatalf("expected HoverResult, got %T", result)
	}
	if !strings.Contains(hov.Contents.Value, "): dict<string, any>") || !strings.Contains(hov.Contents.Value, "remoteAddr") {
		t.Fatalf("net.dial hover = %q, want a dict<string, any> result naming its keys", hov.Contents.Value)
	}
}
