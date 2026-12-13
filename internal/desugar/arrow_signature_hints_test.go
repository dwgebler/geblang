package desugar

import (
	"strings"
	"testing"

	"geblang/internal/ast"
	"geblang/internal/parser"
)

func arrowParamTypes(program *ast.Program) []string {
	var got []string
	ast.Inspect(program, func(node any) {
		if fn, ok := node.(*ast.FunctionLiteral); ok && fn.Arrow {
			for _, param := range fn.Parameters {
				got = append(got, param.Type.String())
			}
		}
	})
	return got
}

func TestArrowsTypeFromSignatureParameters(t *testing.T) {
	cases := map[string]string{
		"func f(func(int, string): bool cb): void {}\nf((a, b) => true);\n":                     "int,string",
		"func f<T>(T x, func(T): T cb): void {}\nf(\"s\", (a) => a);\n":                         "string",
		"func f(int x, func(list<int>): int cb): void {}\nf(cb: (a) => 1, x: 2);\n":             "list<int>",
		"class C { func C(func(int): int cb) {} }\nC((a) => a);\n":                              "int",
		"class C { static func s(func(?string): int cb): int { return 1; } }\nC.s((a) => 1);\n": "?string",
	}
	for src, want := range cases {
		program := parseProgram(t, src)

		err := Arrows(program)

		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got := strings.Join(arrowParamTypes(program), ","); got != want {
			t.Fatalf("%s: parameter types = %s, want %s", src, got, want)
		}
	}
}

func TestArrowsTypeFromBoundSignatureVariable(t *testing.T) {
	program := parseProgram(t, "runner((a) => a);\n")
	ref, err := parser.ParseTypeRef("func(func(int): int): int")
	if err != nil {
		t.Fatal(err)
	}

	err = ArrowsWith(program, map[string]*ast.TypeRef{"runner": ref})

	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(arrowParamTypes(program), ","); got != "int" {
		t.Fatalf("parameter types = %s, want int", got)
	}
}

func TestArrowsCopySignatureParameterTypes(t *testing.T) {
	program := parseProgram(t, "func f(func(list<int>): int cb): void {}\nf((a) => 1);\nf((b) => 2);\n")

	if err := Arrows(program); err != nil {
		t.Fatal(err)
	}

	var params []*ast.TypeRef
	ast.Inspect(program, func(node any) {
		if fn, ok := node.(*ast.FunctionLiteral); ok && fn.Arrow {
			params = append(params, fn.Parameters[0].Type)
		}
	})
	params[0].Arguments[0].Name = "string"
	if got := params[1].String(); got != "list<int>" {
		t.Fatalf("second arrow shares the first arrow's type: %s", got)
	}
	if got := strings.Join(arrowParamTypes(program), ","); got != "list<string>,list<int>" {
		t.Fatalf("parameter types = %s", got)
	}
}
