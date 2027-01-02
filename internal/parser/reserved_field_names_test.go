package parser_test

import (
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestReservedFieldNames_OtherNamesStayReserved(t *testing.T) {
	for name, source := range map[string]string{
		"local":         `func f(): void { let type = 1; }`,
		"parameter":     `func f(string parent): void {}`,
		"static type":   `class C { static string type = "x"; }`,
		"static const":  `class C { static const type = "x"; }`,
		"type alias":    `class C { type parent = int; }`,
		"method's body": `class C { func m(): void { string class = "x"; } }`,
	} {
		t.Run(name, func(t *testing.T) {
			// Act
			p := parser.New(lexer.New(source))
			p.ParseProgram()

			// Assert
			if len(p.Errors()) == 0 {
				t.Fatalf("%s was accepted", source)
			}
		})
	}
}

func TestReservedFieldNames_ExpressionsInMethodsAreUnchanged(t *testing.T) {
	// Arrange
	source := `class C { int in = 1; func m(any x, any y): void { x in y; x is y; x as int; } }`

	// Act
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()

	// Assert
	if got := strings.Join(p.Errors(), "; "); got != "" || len(program.Statements) != 1 {
		t.Fatalf("errors %q, %d statements", got, len(program.Statements))
	}
}
