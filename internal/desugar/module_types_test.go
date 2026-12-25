package desugar

import (
	"strings"
	"testing"

	"geblang/internal/ast"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestModuleTypeNames_SpellOutTheModuleOnlyWhenThePrefixNamesAnother(t *testing.T) {
	for _, tc := range []struct{ name, imports, written, want string }{
		{"alias is another module", "import web.http as http;", "http.Request", "web.http.Request"},
		{"alias is no module", "import web.http as wh;", "wh.Request", "wh.Request"},
		{"alias is its own module", "import http;", "http.Request", "http.Request"},
		{"two imports swap names", "import http as json; import json as http;", "http.Request", "json.Request"},
		{"inside a list of unions", "import web.http as http;", "list<http.Request|int>", "list<web.http.Request|int>"},
		{"inside a callable", "import web.http as http;", "func(http.Request): ?http.Response", "func(web.http.Request): ?web.http.Response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			p := parser.New(lexer.New(tc.imports + "\nfunc f(" + tc.written + " value): void {}\n"))
			program := p.ParseProgram()
			if len(p.Errors()) > 0 {
				t.Fatal(p.Errors())
			}

			// Act
			for range 2 {
				HideModuleAliases(program, nil, func(alias, module string) bool { return false })
				ModuleTypeNames(program, nil)
			}

			// Assert
			fn := program.Statements[len(program.Statements)-1].(*ast.FunctionStatement)
			if got := fn.Parameters[0].Type.String(); strings.ReplaceAll(got, " ", "") != strings.ReplaceAll(tc.want, " ", "") {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
