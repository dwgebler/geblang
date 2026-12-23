package lsp

import (
	"strings"
	"testing"
)

// completeAt completes at the "|" in source.
func completeAt(t *testing.T, source string) []CompletionItem {
	t.Helper()
	head, tail, ok := strings.Cut(source, "|")
	if !ok {
		t.Fatalf("no cursor in %q", source)
	}
	s, _ := newTestServer()
	uri := "file:///tmp/receiver.gb"
	s.docs[uri] = head + tail
	line := strings.Count(head, "\n")
	return s.completions(CompletionParams{TextDocumentPositionParams: TextDocumentPositionParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Position:     Position{Line: line, Character: len(head) - strings.LastIndex(head, "\n") - 1},
	}})
}

func TestMemberCompletion_UsesTheDeclaredType(t *testing.T) {
	const isMethod, withStatus, upper, push = "isMethod", "withStatus", "upper", "push"
	for name, tc := range map[string]struct{ src, want string }{
		"parameter":              {"import http;\nfunc f(http.Request r): void {\n    r.|\n}\n", isMethod},
		"parameter, no brace":    {"import http;\nfunc f(http.Request r): void {\n    r.|", isMethod},
		"parameter, bare":        {"func f(Request r): void {\n    r.|\n}\n", isMethod},
		"parameter, aliased":     {"import http as h;\nfunc f(h.Request r): void {\n    r.|\n}\n", isMethod},
		"parameter, renamed":     {"from http import Request as Rq;\nfunc f(Rq r): void {\n    r.|\n}\n", isMethod},
		"second parameter":       {"import http;\nfunc f(int n, http.Response r): void {\n    r.|\n}\n", withStatus},
		"method parameter":       {"import http;\nclass C {\n    func f(http.Request r): void {\n        r.|\n    }\n}\n", isMethod},
		"closure parameter":      {"import http;\nlet f = func(http.Request r): void {\n    r.|\n};\n", isMethod},
		"handler argument":       {"import http;\nhttp.listen(\":0\", func(http.Request r): http.Response {\n    let a = r.|\n    return http.response(\"x\");\n});\n", isMethod},
		"inside a call":          {"import http;\nimport io;\nfunc f(http.Request r): void {\n    io.println(r.|);\n}\n", isMethod},
		"inside an open call":    {"import http;\nimport io;\nfunc f(http.Request r): void {\n    io.println(r.|\n}\n", isMethod},
		"in a condition":         {"import http;\nfunc f(http.Request r): void {\n    if (r.|) {\n    }\n}\n", isMethod},
		"partly typed member":    {"import http;\nfunc f(http.Request r): void {\n    r.isM|\n}\n", isMethod},
		"code follows":           {"import http;\nfunc f(http.Request r): void {\n    r.|\n    let x = 1;\n}\nfunc g(): void {}\n", isMethod},
		"nullable":               {"import http;\nfunc f(?http.Request r): void {\n    r?.|\n}\n", isMethod},
		"nullable declaration":   {"import http;\n?http.Request r = null;\nr?.|", isMethod},
		"generic list":           {"list<string> r = [];\nr.|", push},
		"array form":             {"func f(string[] r): void {\n    r.|\n}\n", push},
		"for-in variable":        {"func f(list<string> xs): void {\n    for (string r in xs) {\n        r.|\n    }\n}\n", upper},
		"match binding":          {"import http;\nfunc f(any v): void {\n    match (v) {\n        case http.Request r: {\n            r.|\n        }\n        default: {}\n    }\n}\n", isMethod},
		"field through this":     {"import http;\nclass C {\n    http.Response r;\n    func f(): void {\n        this.r.|\n    }\n}\n", withStatus},
		"parameter over outer":   {"import http;\nstring r = \"\";\nfunc f(http.Request r): void {\n    r.|\n}\n", isMethod},
		"outer beside parameter": {"import http;\nstring r = \"\";\nfunc f(http.Request r): void {}\nr.|", upper},
		"wide text before":       {"import http;\nfunc f(http.Request r): void {\n    let s = \"\u00e9\" + r.|\n}\n", isMethod},
	} {
		t.Run(name, func(t *testing.T) {
			src := tc.src
			items := completeAt(t, src)

			if _, ok := findCompletion(items, tc.want); !ok {
				first := ""
				if len(items) > 0 {
					first = items[0].Label
				}
				t.Fatalf("no %s among %d items (first %q)", tc.want, len(items), first)
			}
			if _, ok := findCompletion(items, "amqp"); ok {
				t.Fatal("got the general list instead of the members")
			}
		})
	}
}

func TestMemberCompletion_UntypedVariableDoesNotBorrowAnotherType(t *testing.T) {
	items := completeAt(t, "func f(string r): void {}\nfunc g(any r): void {\n    r.|\n}\n")

	if _, ok := findCompletion(items, "upper"); ok {
		t.Fatal("an any parameter completed with string methods")
	}
}

func TestSignatureHelp_ParameterReceiver(t *testing.T) {
	s, _ := newTestServer()
	uri := "file:///tmp/receiver.gb"
	s.docs[uri] = "import http;\nfunc f(?http.Response r): void {\n    r.withStatus(\n}\n"

	help := s.signatureHelp(SignatureHelpParams{TextDocumentPositionParams: TextDocumentPositionParams{
		TextDocument: TextDocumentIdentifier{URI: uri}, Position: Position{Line: 2, Character: 17},
	}})

	if len(help.Signatures) != 1 || help.Signatures[0].Label != "(int status): Response" {
		t.Fatalf("got %+v", help)
	}
}

func TestNativeModuleAlias_CompletionSignatureAndHover(t *testing.T) {
	const imports = "import http as h;\n"
	want, _ := lookupFunction("http", "response")
	s, _ := newTestServer()
	uri := "file:///tmp/alias.gb"

	items := completeAt(t, imports+"h.|")
	if _, ok := findCompletion(items, "response"); !ok || len(items) != len(moduleCompletionItems("http")) {
		t.Fatalf("got %d items, want the members of http", len(items))
	}

	s.docs[uri] = imports + "h.response("
	help := s.signatureHelp(SignatureHelpParams{TextDocumentPositionParams: TextDocumentPositionParams{
		TextDocument: TextDocumentIdentifier{URI: uri}, Position: Position{Line: 1, Character: 11},
	}})
	if len(help.Signatures) != 1 || help.Signatures[0].Label != want.Signature() {
		t.Fatalf("got signature help %+v, want %q", help, want.Signature())
	}

	s.docs[uri] = imports + "h.response(\"x\");\n"
	if got := hoverAt(t, s, uri, 1, 4); !strings.Contains(got, want.Signature()) {
		t.Fatalf("got hover %q, want %q", got, want.Signature())
	}
}
