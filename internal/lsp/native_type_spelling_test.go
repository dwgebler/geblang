package lsp

import (
	"slices"
	"strings"
	"testing"
)

func applyEdits(source string, edits []TextEdit) string {
	lines := strings.Split(source, "\n")
	offset := func(p Position) int {
		total := 0
		for _, line := range lines[:p.Line] {
			total += len(line) + 1
		}
		return total + byteOffset(lines[p.Line], p.Character)
	}
	ordered := slices.Clone(edits)
	slices.SortFunc(ordered, func(a, b TextEdit) int { return offset(b.Range.Start) - offset(a.Range.Start) })
	for _, e := range ordered {
		source = source[:offset(e.Range.Start)] + e.NewText + source[offset(e.Range.End):]
	}
	return source
}

func ambientQuickFixes(t *testing.T, source string) []CodeAction {
	t.Helper()
	s, _ := newTestServer()
	uri := "file://" + t.TempDir() + "/main.gb"
	s.docs[uri] = source
	var ambient []Diagnostic
	for _, d := range s.analyze(uri, source) {
		if d.Code == "ambient-type" {
			ambient = append(ambient, d)
		}
	}
	if len(ambient) == 0 {
		t.Fatalf("no ambient-type diagnostic for %q", source)
	}
	return s.codeAction(CodeActionParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Context:      CodeActionContext{Diagnostics: ambient[:1]},
	}).([]CodeAction)
}

func TestAmbientTypeQuickFix_RewritesTheFile(t *testing.T) {
	const use = "func f(Request r): void {}\n"
	const fixed = "func f(http.Request r): void {}\n"
	for name, tc := range map[string]struct{ src, title, want string }{
		"imported":         {"import http;\n" + use, "Write http.Request", "import http;\n" + fixed},
		"aliased":          {"import http as h;\n" + use, "Write h.Request", "import http as h;\nfunc f(h.Request r): void {}\n"},
		"nullable":         {"import http;\nfunc f(?Request r): void {}\n", "Write http.Request", "import http;\nfunc f(?http.Request r): void {}\n"},
		"after imports":    {"import io;\nfrom math import sqrt,\n    floor;\n\n" + use, "Add 'import http;' and write http.Request", "import io;\nfrom math import sqrt,\n    floor;\nimport http;\n\n" + fixed},
		"after module":     {"module m;\n\n" + use, "Add 'import http;' and write http.Request", "module m;\n\nimport http;\n\n" + fixed},
		"no imports":       {use, "Add 'import http;' and write http.Request", "import http;\n\n" + fixed},
		"shebang":          {"#!/usr/bin/env geblang\n" + use, "Add 'import http;' and write http.Request", "#!/usr/bin/env geblang\nimport http;\n\n" + fixed},
		"file comment":     {"/* Notes. */\n\n" + use, "Add 'import http;' and write http.Request", "/* Notes. */\n\nimport http;\n\n" + fixed},
		"attached comment": {"/** Does it. */\n" + use, "Add 'import http;' and write http.Request", "import http;\n\n/** Does it. */\n" + fixed},
		"name taken":       {"import web.http;\n" + use, "Add 'from http import Request;'", "import web.http;\nfrom http import Request;\n" + use},
		"windows newlines": {"import io;\r\n" + use, "Add 'import http;' and write http.Request", "import io;\r\nimport http;\r\n" + fixed},
		"after wide text":  {"import http;\nlet s = \"\U0001F600\"; any v = 1; let b = v instanceof Request;\n", "Write http.Request", "import http;\nlet s = \"\U0001F600\"; any v = 1; let b = v instanceof http.Request;\n"},
	} {
		t.Run(name, func(t *testing.T) {
			actions := ambientQuickFixes(t, tc.src)

			if len(actions) != 1 || actions[0].Title != tc.title || !actions[0].IsPreferred {
				t.Fatalf("got actions %+v, want one preferred %q", actions, tc.title)
			}
			for uri, edits := range actions[0].Edit.Changes {
				got := applyEdits(tc.src, edits)
				if got != tc.want {
					t.Fatalf("got %q, want %q", got, tc.want)
				}
				s, _ := newTestServer()
				for _, d := range s.analyze(uri, got) {
					if d.Code == "ambient-type" || d.Severity == 1 {
						t.Fatalf("after the fix: %+v", d)
					}
				}
			}
		})
	}
}

func TestAmbientTypeQuickFix_OffersEachOwner(t *testing.T) {
	actions := ambientQuickFixes(t, "func f(Pattern p): void {}\n")

	var titles []string
	for _, a := range actions {
		titles = append(titles, a.Title)
		if a.IsPreferred {
			t.Fatalf("%q is preferred although there is a choice", a.Title)
		}
	}
	want := []string{"Add 'import pcre;' and write pcre.Pattern", "Add 'import re;' and write re.Pattern"}
	if !slices.Equal(titles, want) {
		t.Fatalf("got %q, want %q", titles, want)
	}
}

func TestAmbientTypeQuickFix_StaleDiagnosticOffersNothing(t *testing.T) {
	s, _ := newTestServer()
	uri := "file:///tmp/stale.gb"
	s.docs[uri] = "import http;\nfunc f(int r): void {}\n"
	stale := Diagnostic{Code: "ambient-type", Range: Range{Start: Position{Line: 1, Character: 7}, End: Position{Line: 1, Character: 8}}}

	actions := s.codeAction(CodeActionParams{TextDocument: TextDocumentIdentifier{URI: uri}, Context: CodeActionContext{Diagnostics: []Diagnostic{stale}}}).([]CodeAction)

	if len(actions) != 0 {
		t.Fatalf("got %+v, want none", actions)
	}
}

var responseSpellings = map[string]struct{ imports, name string }{
	"qualified":   {"import http;", "http.Response"},
	"aliased":     {"import http as h;", "h.Response"},
	"from-import": {"from http import Response;", "Response"},
	"renamed":     {"from http import Response as Reply;", "Reply"},
	"bare":        {"import http;", "Response"},
}

func TestNativeTypeSpelling_CompletionListsTheMethods(t *testing.T) {
	for name, tc := range responseSpellings {
		t.Run(name, func(t *testing.T) {
			s, _ := newTestServer()
			uri := "file:///tmp/spelling.gb"
			s.docs[uri] = tc.imports + "\n" + tc.name + " r = make();\nr."

			items := s.completions(CompletionParams{TextDocumentPositionParams: TextDocumentPositionParams{
				TextDocument: TextDocumentIdentifier{URI: uri}, Position: Position{Line: 2, Character: 2},
			}})

			if _, ok := findCompletion(items, "withStatus"); !ok || len(items) != len(lookupClassMethods("http.Response")) {
				t.Fatalf("got %d items without the methods of http.Response", len(items))
			}
		})
	}
}

func TestNativeTypeSpelling_SignatureHelpFindsTheMethod(t *testing.T) {
	for name, tc := range responseSpellings {
		t.Run(name, func(t *testing.T) {
			s, _ := newTestServer()
			uri := "file:///tmp/spelling.gb"
			s.docs[uri] = tc.imports + "\n" + tc.name + " r = make();\nr.withStatus();\n"

			help := s.signatureHelp(SignatureHelpParams{TextDocumentPositionParams: TextDocumentPositionParams{
				TextDocument: TextDocumentIdentifier{URI: uri}, Position: Position{Line: 2, Character: 13},
			}})

			if len(help.Signatures) != 1 || help.Signatures[0].Label != "(int status): Response" {
				t.Fatalf("got %+v", help)
			}
		})
	}
}

func TestNativeTypeSpelling_HoverDescribesTheType(t *testing.T) {
	want := stdlibCatalog()["http"].Classes["Response"]
	for name, tc := range responseSpellings {
		t.Run(name, func(t *testing.T) {
			s, _ := newTestServer()
			uri := "file:///tmp/spelling.gb"
			s.docs[uri] = tc.imports + "\n" + tc.name + " r = make();\n"

			if got := hoverAt(t, s, uri, 1, len(tc.name)-1); !strings.Contains(got, want) {
				t.Fatalf("got %q, want the http.Response description", got)
			}
		})
	}
}

func TestNativeTypeSpelling_OwnClassIsNotTheNativeOne(t *testing.T) {
	s, _ := newTestServer()
	uri := "file:///tmp/spelling.gb"
	s.docs[uri] = "class Response { int mine = 1; }\nResponse r = Response();\nr."

	items := s.completions(CompletionParams{TextDocumentPositionParams: TextDocumentPositionParams{
		TextDocument: TextDocumentIdentifier{URI: uri}, Position: Position{Line: 2, Character: 2},
	}})

	if _, ok := findCompletion(items, "withStatus"); ok {
		t.Fatal("own class Response completed with the methods of http.Response")
	}
	if got := hoverAt(t, s, uri, 1, 2); !strings.Contains(got, "class Response") {
		t.Fatalf("got hover %q, want the own class", got)
	}
}
