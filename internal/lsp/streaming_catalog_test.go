package lsp

import (
	"strings"
	"testing"
)

func TestStreamingSignatureHelpShowsEventCountsAndReaderTypes(t *testing.T) {
	for _, module := range []string{"json", "yaml", "xml", "csv"} {
		for _, function := range []string{"stream", "reader"} {
			t.Run(module+"."+function, func(t *testing.T) {
				server, _ := newTestServer()
				uri := "file:///tmp/streaming-signatures.gb"
				line := module + "." + function + "("
				server.docs[uri] = "import " + module + ";\n" + line

				help := server.signatureHelp(SignatureHelpParams{TextDocumentPositionParams: TextDocumentPositionParams{
					TextDocument: TextDocumentIdentifier{URI: uri},
					Position:     Position{Line: 1, Character: len(line)},
				}})

				result := "int"
				params := "any source, any handler"
				if function == "reader" {
					result = strings.ToUpper(module[:1]) + module[1:] + "Reader"
					params = "any source"
				}
				if module == "yaml" {
					params += ", dict<string, any> opts = {}"
				}
				want := function + "(" + params + "): " + result
				if len(help.Signatures) != 1 || !strings.Contains(help.Signatures[0].Label, want) {
					t.Fatalf("signature help = %+v, want %q", help, want)
				}
			})
		}
	}
}
