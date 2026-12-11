package desugar

import (
	"strings"
	"testing"

	"geblang/internal/ast"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func parseProgram(t *testing.T, src string) *ast.Program {
	t.Helper()
	p := parser.New(lexer.New(src))
	program := p.ParseProgram()
	if errs := p.Errors(); len(errs) > 0 {
		t.Fatalf("parse errors: %v", errs)
	}
	return program
}

func firstArrowParamType(t *testing.T, program *ast.Program) *ast.TypeRef {
	t.Helper()
	var found *ast.TypeRef
	ast.Inspect(program, func(node any) {
		if fn, ok := node.(*ast.FunctionLiteral); ok && fn.Arrow && found == nil && len(fn.Parameters) > 0 {
			found = fn.Parameters[0].Type
		}
	})
	if found == nil {
		t.Fatal("no arrow parameter found")
	}
	return found
}

func TestArrowsWithOuterBindings(t *testing.T) {
	program := parseProgram(t, "ws.map((w) => w.upper());\n")
	ref, err := parser.ParseTypeRef("list<string>")
	if err != nil {
		t.Fatal(err)
	}
	if err := ArrowsWith(program, map[string]*ast.TypeRef{"ws": ref}); err != nil {
		t.Fatal(err)
	}
	if got := firstArrowParamType(t, program); got.Inferred || got.String() != "string" {
		t.Fatalf("parameter type = %s (inferred=%v), want string", got.String(), got.Inferred)
	}
}

func TestArrowsTypeFromNamedPartnerArgument(t *testing.T) {
	cases := map[string]string{
		"xs.reduce(combine: (a, b) => a + b, initial: 0);\n":    "int,int",
		"xs.reduce(initial: \"\", combine: (a, b) => a + b);\n": "string,int",
		"xs.reduce((a, b) => a + b, initial: 0);\n":             "int,int",
		"xs.scan(initial: 0, combine: (a, b) => a + b);\n":      "int,int",
		"xs.zipWith(other: [\"a\"], combine: (n, s) => n);\n":   "int,string",
	}
	ref, err := parser.ParseTypeRef("list<int>")
	if err != nil {
		t.Fatal(err)
	}
	for src, want := range cases {
		program := parseProgram(t, src)
		if err := ArrowsWith(program, map[string]*ast.TypeRef{"xs": ref}); err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		var got []string
		ast.Inspect(program, func(node any) {
			if fn, ok := node.(*ast.FunctionLiteral); ok && fn.Arrow {
				for _, param := range fn.Parameters {
					got = append(got, param.Type.String())
				}
			}
		})
		if strings.Join(got, ",") != want {
			t.Fatalf("%s: parameter types = %v, want %s", src, got, want)
		}
	}
}
