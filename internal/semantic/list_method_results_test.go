package semantic_test

import (
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/semantic"
)

func TestListMethodResultsKeepTheElementType(t *testing.T) {
	source := `list<int> xs = [3, 1];
list<int> a = xs.sorted();
list<list<int>> b = xs.partition((int n) => n > 1);
list<string> c = xs.filter((int n) => n > 1);
list<string> d = xs.copy().push(2);
`
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}

	diagnostics := semantic.New().Analyze(program)

	var got []string
	for _, d := range diagnostics {
		got = append(got, d.Message)
	}
	want := []string{"cannot assign list<int> to list<string> c", "cannot assign list<int> to list<string> d"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
