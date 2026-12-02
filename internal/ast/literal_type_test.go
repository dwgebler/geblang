package ast_test

import (
	"geblang/internal/ast"
	"geblang/internal/parser"
	"testing"
)

func TestIntegerLiteralUnionTargetIsUnambiguous(t *testing.T) {
	for _, tc := range []struct{ spec, want string }{
		{"float|string", "float"}, {"decimal|string", "decimal"}, {"int|float", "int"},
		{"float|decimal", ""}, {"decimal|float", ""}, {"float|any", "int"},
		{"?float|string", "float"}, {"list<int>|float", "float"}, {"list<float|decimal>", ""},
	} {
		t.Run(tc.spec, func(t *testing.T) {
			ref, err := parser.ParseTypeRef(tc.spec)
			if err != nil {
				t.Fatal(err)
			}
			if got := ast.IntegerLiteralTarget(ref); got != tc.want {
				t.Fatalf("target=%q, want %q", got, tc.want)
			}
		})
	}
}
