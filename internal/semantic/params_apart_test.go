package semantic_test

import (
	"slices"
	"testing"

	"geblang/internal/ast"
	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/semantic"
)

func TestSetParamsApart_LeavesADecoratorOfADeclarationWithTheTypeNames(t *testing.T) {
	cases := []struct{ name, source string }{
		{"function", `@tag(func(Item a): Item { return a; }) func f<Item>(Item v): void { Item w = v; }`},
		{"method", `class Row<Item> { @tag(func(Item a): Item { return a; }) func m(): void { } }`},
		{"generic method", `class Row { @tag(func(Item a): Item { return a; }) func m<Item>(Item v): void { } }`},
		{"field", `class Row<Item> { @tag(func(Item a): Item { return a; }) any held = 1; }`},
		{"parameter", `class Row<Item> { func m(@tag(func(Item a): Item { return a; }) any v): void { } }`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := parser.New(lexer.New("class Item { }\n" + tc.source))
			program := p.ParseProgram()
			if errs := p.Errors(); len(errs) > 0 {
				t.Fatalf("parse: %v", errs)
			}
			program.ParamsApart = map[string]string{"Item": "Item_param"}

			defer semantic.SetParamsApart(program)()

			if got := slices.Compact(typesInDecorators(program)); !slices.Equal(got, []string{"Item"}) {
				t.Fatalf("types in the decorator are %v, want only Item", got)
			}
		})
	}
}

func typesInDecorators(program *ast.Program) []string {
	var names []string
	ast.Inspect(program, func(node any) {
		if decorator, ok := node.(*ast.Decorator); ok {
			ast.Inspect(decorator, func(inner any) {
				if ref, ok := inner.(*ast.TypeRef); ok {
					names = append(names, ref.Name)
				}
			})
		}
	})
	return names
}
