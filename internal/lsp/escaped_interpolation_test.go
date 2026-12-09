package lsp

import (
	"strings"
	"testing"
)

func TestRenameAndReferencesSkipEscapedInterpolation(t *testing.T) {
	s, _ := newTestServer()
	uri := "file:///tmp/escaped.gb"
	line := `io.println("price \${value} is ${value} \\${value}");`
	s.docs[uri] = "int value = 1;\n" + line + "\n"
	at := TextDocumentPositionParams{TextDocument: TextDocumentIdentifier{URI: uri}, Position: Position{Line: 0, Character: 5}}

	edits := s.rename(RenameParams{TextDocumentPositionParams: at, NewName: "count"}).(WorkspaceEdit).Changes[uri]
	locs := s.references(ReferenceParams{TextDocumentPositionParams: at, Context: ReferenceContext{IncludeDeclaration: true}}).([]Location)

	escaped := strings.Index(line, `\${value}`)
	live := strings.Index(line, " is ${value}") + len(" is ${")
	afterBackslash := strings.LastIndex(line, "value")
	if len(edits) != 3 || len(locs) != 3 {
		t.Fatalf("want the declaration and the two live interpolations, got edits %+v refs %+v", edits, locs)
	}
	for i, want := range []int{live, afterBackslash} {
		if got := edits[i+1].Range.Start.Character; got != want || got == escaped+3 {
			t.Fatalf("edit %d at %d, want %d: %+v", i+1, got, want, edits)
		}
	}
}
