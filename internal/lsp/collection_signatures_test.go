package lsp

import (
	"strings"
	"testing"
)

func TestRangeEditorMembersDistinguishFieldsFromMethods(t *testing.T) {
	for _, tc := range []struct {
		name, detail string
		kind         int
		callable     bool
	}{
		{"start", "start: int", completionKindField, false},
		{"end", "end: int", completionKindField, false},
		{"step", "step: int", completionKindField, false},
		{"length", "length(): int", completionKindFunction, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newTestServer()
			uri := "file:///tmp/range-members.gb"
			s.docs[uri] = "range values = 1..5;\nvalues."
			position := TextDocumentPositionParams{TextDocument: TextDocumentIdentifier{URI: uri}, Position: Position{Line: 1, Character: len("values.")}}

			items := s.completions(CompletionParams{TextDocumentPositionParams: position})

			item, ok := findCompletion(items, tc.name)
			if !ok || item.Kind != tc.kind || item.Detail != tc.detail {
				t.Errorf("completion = %+v, want kind %d and detail %q", item, tc.kind, tc.detail)
			}

			s.docs[uri] += tc.name
			position.Position.Character++
			hover, ok := s.hover(position).(HoverResult)
			if !ok || !strings.Contains(hover.Contents.Value, "\n"+tc.detail+"\n") {
				t.Errorf("hover = %+v, want %q", hover, tc.detail)
			}

			s.docs[uri] += "("
			position.Position.Character = len("values." + tc.name + "(")
			help := s.signatureHelp(SignatureHelpParams{TextDocumentPositionParams: position})
			if tc.callable {
				if len(help.Signatures) != 1 || help.Signatures[0].Label != tc.detail {
					t.Errorf("method signature = %+v, want %q", help, tc.detail)
				}
			} else if len(help.Signatures) != 0 {
				t.Errorf("field offers a call signature: %+v", help)
			}
		})
	}
}

func TestRangeFieldsDoNotOfferSignaturesFromShadowedModules(t *testing.T) {
	for _, tc := range []struct{ receiver, field string }{
		{"process", "start"},
		{"curses", "end"},
	} {
		t.Run(tc.receiver+"."+tc.field, func(t *testing.T) {
			s, _ := newTestServer()
			uri := "file:///tmp/range-shadowed-module.gb"
			line := tc.receiver + "." + tc.field + "("
			s.docs[uri] = "import " + tc.receiver + ";\nrange " + tc.receiver + " = 1..5;\n" + line

			help := s.signatureHelp(SignatureHelpParams{TextDocumentPositionParams: TextDocumentPositionParams{
				TextDocument: TextDocumentIdentifier{URI: uri}, Position: Position{Line: 2, Character: len(line)},
			}})

			if len(help.Signatures) != 0 {
				t.Errorf("field offers shadowed module's call signature: %+v", help)
			}
		})
	}
}

func TestShortestPathEditorSignaturesIncludeNull(t *testing.T) {
	for _, tc := range []struct{ name, declaration, receiver string }{
		{"dictionary", "dict graph;", "graph"},
		{"module", "import collections;", "collections"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newTestServer()
			uri := "file:///tmp/shortest-path.gb"
			line := tc.receiver + ".shortestPath("
			s.docs[uri] = tc.declaration + "\n" + line
			position := TextDocumentPositionParams{TextDocument: TextDocumentIdentifier{URI: uri}, Position: Position{Line: 1, Character: len(line)}}

			help := s.signatureHelp(SignatureHelpParams{TextDocumentPositionParams: position})

			if len(help.Signatures) != 1 || !strings.Contains(help.Signatures[0].Label, "): ?list<any>") || !strings.Contains(help.Signatures[0].Documentation, "null") {
				t.Errorf("signature help must describe nullable path: %+v", help)
			}
			position.Position.Character = len(tc.receiver) + 3
			hover, ok := s.hover(position).(HoverResult)
			if !ok || !strings.Contains(hover.Contents.Value, "): ?list<any>") || !strings.Contains(hover.Contents.Value, "null") {
				t.Errorf("hover must describe nullable path: %+v", hover)
			}
		})
	}
}

func TestPrimitiveHoverPreservesModuleMembersOutsideLocalScope(t *testing.T) {
	call := "collections.reduce([1, 2], func(int acc, int value): int { return acc + value; }, 0);"
	for _, tc := range []struct{ name, body string }{
		{"other function", "func local(): void {\n    list collections = [1];\n}\n" + call},
		{"closed block", "if (true) {\n    list collections = [1];\n}\n" + call},
		{"later declaration", call + "\nlist collections = [1];"},
		{"later local", "func local(): void {\n" + call + "\nlist collections = [1];\n}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newTestServer()
			uri := "file:///tmp/scoped-module-hover.gb"
			s.docs[uri] = "import collections;\n" + tc.body
			cursor := position(t, s.docs[uri], "reduce", 1)

			hover, ok := s.hover(TextDocumentPositionParams{
				TextDocument: TextDocumentIdentifier{URI: uri}, Position: cursor,
			}).(HoverResult)

			if !ok || !strings.Contains(hover.Contents.Value, "reduce(list<any> values, func reducer, any initial)") {
				t.Errorf("out-of-scope local overrides module hover: %+v", hover)
			}
		})
	}
}
