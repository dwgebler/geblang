package parser_test

import (
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func parenSource(depth int) string {
	return "let x = " + strings.Repeat("(", depth) + "1" + strings.Repeat(")", depth) + ";\n"
}

func blockSource(depth int) string {
	return "func f(): void {\n" + strings.Repeat("if (true) {\n", depth) + strings.Repeat("}\n", depth) + "}\n"
}

func TestParser_NestingBelowLimit_Parses(t *testing.T) {
	for name, src := range map[string]string{"parens": parenSource(990), "blocks": blockSource(990)} {
		// Arrange
		p := parser.New(lexer.New(src))

		// Act
		p.ParseProgram()

		// Assert
		if errs := p.Errors(); len(errs) != 0 {
			t.Fatalf("%s: unexpected errors %v", name, errs)
		}
	}
}

func TestParser_NestingPastLimit_ReportsOneError(t *testing.T) {
	for name, src := range map[string]string{"parens": parenSource(1200), "blocks": blockSource(1200), "huge parens": parenSource(100000)} {
		// Arrange
		p := parser.New(lexer.New(src))

		// Act
		p.ParseProgram()

		// Assert
		errs := p.Errors()
		if len(errs) != 1 || !strings.Contains(errs[0], "code is nested more than 1000 levels deep") {
			t.Fatalf("%s: errors %v", name, errs)
		}
	}
}
