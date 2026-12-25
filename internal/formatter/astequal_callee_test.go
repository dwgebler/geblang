package formatter

import (
	"reflect"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestRoundTripGuardComparesCalleeParens(t *testing.T) {
	parse := func(src string) reflect.Value {
		program := parser.New(lexer.New(src)).ParseProgram()
		return reflect.ValueOf(program.Statements)
	}
	cases := []struct {
		a, b string
		same bool
	}{
		{"(p.f)(1);", "p.f(1);", false},
		{"(p?.f)(1);", "p?.f(1);", false},
		{"let r = (p.f)(_);", "let r = p.f(_);", false},
		{"let r = 1 |> (p.f);", "let r = 1 |> p.f;", false},
		{"defer (p.f)(1);", "defer p.f(1);", false},
		{"let r = (p.f).g(1);", "let r = p.f.g(1);", true},
		{"let r = (p.f);", "let r = p.f;", true},
	}
	for _, c := range cases {
		if got := astEquivalent(parse(c.a), parse(c.b)); got != c.same {
			t.Fatalf("astEquivalent(%q, %q) = %v, want %v", c.a, c.b, got, c.same)
		}
	}
}
