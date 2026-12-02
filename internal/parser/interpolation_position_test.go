package parser

import (
	"testing"

	"geblang/internal/ast"
	"geblang/internal/lexer"
)

func TestInterpolatedExpressionsKeepSourceColumns(t *testing.T) {
	src := "let a = \"x ${foo} ${bar}\";\nlet b = \"\"\"line\n  ${baz}\"\"\";\nlet c = \"\u00e9${qux}\";\n"
	p := New(lexer.New(src))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	want := map[string][2]int{"foo": {1, 14}, "bar": {1, 21}, "baz": {3, 5}, "qux": {4, 13}}
	for _, stmt := range program.Statements {
		decl, ok := stmt.(*ast.DeclarationStatement)
		if !ok {
			t.Fatalf("unexpected statement %T", stmt)
		}
		str, ok := decl.Value.(*ast.InterpolatedString)
		if !ok {
			t.Fatalf("expected interpolated string, got %T", decl.Value)
		}
		for _, part := range str.Parts {
			ident, ok := part.(*ast.Identifier)
			if !ok {
				continue
			}
			pos, known := want[ident.Value]
			if !known {
				t.Fatalf("unexpected identifier %s", ident.Value)
			}
			if ident.Token.Line != pos[0] || ident.Token.Column != pos[1] {
				t.Fatalf("%s at %d:%d, want %d:%d", ident.Value, ident.Token.Line, ident.Token.Column, pos[0], pos[1])
			}
			delete(want, ident.Value)
		}
	}
	if len(want) != 0 {
		t.Fatalf("identifiers not found: %v", want)
	}
}
