package parser_test

import (
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestDestructuringPattern_AnythingButPlainNames_IsRejected(t *testing.T) {
	for _, source := range []string{
		"let {a: b} = d;", "const {a: b, c} = d;", "{a: b} = d;", "export let {a: b} = d;",
		"let {a b} = d;", "let {a,, b} = d;", "let {, a} = d;", `let {"a"} = d;`, "let {a = 5} = d;", "let {int a} = d;",
		"let {a, {b}} = d;", "let {class} = d;", "let {a.b} = d;", "let {a as b} = d;",
		"let [a: b] = d;", "let [a b] = d;", "let [a, , b] = d;", "let [a, [b, c]] = d;", "let [1] = d;",
	} {
		p := parser.New(lexer.New(source))
		p.ParseProgram()
		if len(p.Errors()) == 0 {
			t.Errorf("%s: accepted", source)
		}
	}
}

func TestDestructuringPattern_Renaming_NamesTheProblemOnce(t *testing.T) {
	p := parser.New(lexer.New("let {name: n, age: a} = d;"))
	p.ParseProgram()
	errors := p.Errors()
	if len(errors) != 1 || !strings.Contains(errors[0], "1:10: destructuring takes plain names separated by commas, got : after name") {
		t.Fatalf("errors = %q", errors)
	}
}

func TestDestructuringPattern_PlainNames_Parse(t *testing.T) {
	for _, source := range []string{
		"let {a, b} = d;", "let {a,} = d;", "let [a, b,] = d;", "let {\n  a, # first\n  b\n} = d;", "const [a] = d;", "{a, b} = d;", "[a, b] = d;", "let {from} = d;",
	} {
		p := parser.New(lexer.New(source))
		p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Errorf("%s: %q", source, p.Errors())
		}
	}
}
