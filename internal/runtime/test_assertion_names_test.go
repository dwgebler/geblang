package runtime

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"
)

func TestTestAssertionNamesMatchRunTestAssertion(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "test_assertions.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "RunTestAssertion" {
			continue
		}
		sw := fn.Body.List[0].(*ast.SwitchStmt)
		for _, stmt := range sw.Body.List {
			for _, expr := range stmt.(*ast.CaseClause).List {
				name, err := strconv.Unquote(expr.(*ast.BasicLit).Value)
				if err != nil {
					t.Fatal(err)
				}
				cases[name] = true
			}
		}
	}
	if len(cases) == 0 {
		t.Fatal("no RunTestAssertion cases found")
	}
	for name := range cases {
		if _, ok := testAssertionNames[name]; !ok {
			t.Errorf("testAssertionNames is missing %q", name)
		}
	}
	for name := range testAssertionNames {
		if !cases[name] {
			t.Errorf("testAssertionNames has %q, which RunTestAssertion does not handle", name)
		}
	}
}

func TestIsTestAssertionName(t *testing.T) {
	for name, want := range map[string]bool{
		"assertEqual": true, "ASSERTTRUE": true, "skip": true, "SKIP": true,
		"getValue": false, "": false, "assertGreaterThanOrEqualButLongerThanBuffer": false,
	} {
		if got := IsTestAssertionName(name); got != want {
			t.Errorf("IsTestAssertionName(%q) = %v, want %v", name, got, want)
		}
	}
}
