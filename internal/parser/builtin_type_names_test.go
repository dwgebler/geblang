package parser_test

import (
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestParserRejectsBuiltinTypeNamesInDeclarations(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{`type string = decimal;`, `1:6: cannot use built-in type name "string" as a type alias name`},
		{`type any = float;`, `1:6: cannot use built-in type name "any" as a type alias name`},
		{`export type list = int;`, `1:13: cannot use built-in type name "list" as a type alias name`},
		{`type String = decimal;`, `1:6: cannot use built-in type name "String" as a type alias name`},
		{`type callable = int;`, `1:6: cannot use built-in type name "callable" as a type alias name`},
		{`class int {}`, `1:7: cannot use built-in type name "int" as a class name`},
		{`export class dict {}`, `1:14: cannot use built-in type name "dict" as a class name`},
		{`interface iterable {}`, `1:11: cannot use built-in type name "iterable" as an interface name`},
		{`enum float { Yes, No }`, `1:6: cannot use built-in type name "float" as an enum name`},
		{`class Box<string> {}`, `1:11: cannot use built-in type name "string" as a type parameter name`},
		{`class Pair<K, void> {}`, `1:15: cannot use built-in type name "void" as a type parameter name`},
		{`interface Holder<bytes> {}`, `1:18: cannot use built-in type name "bytes" as a type parameter name`},
		{`func id<int>(any v): any { return v; }`, `1:9: cannot use built-in type name "int" as a type parameter name`},
		{`func id<Float>(float v): float { return v; }`, `1:9: cannot use built-in type name "Float" as a type parameter name`},
		{"class C {\n    func m<set>(any v): any { return v; }\n}", `2:12: cannot use built-in type name "set" as a type parameter name`},
		{"class C {\n    static func m<decimal>(any v): any { return v; }\n}", `2:19: cannot use built-in type name "decimal" as a type parameter name`},
		{"interface I {\n    func m<range>(any v): any;\n}", `2:12: cannot use built-in type name "range" as a type parameter name`},
		{`func f<T, generator implements any>(T v): T { return v; }`, `1:11: cannot use built-in type name "generator" as a type parameter name`},
	} {
		t.Run(tc.source, func(t *testing.T) {
			p := parser.New(lexer.New(tc.source))
			p.ParseProgram()
			if got := strings.Join(p.Errors(), "\n"); got != tc.want {
				t.Fatalf("errors = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParserRejectsKeywordTypeNamesInDeclarations(t *testing.T) {
	for _, source := range []string{`type bool = int;`, `class null {}`, `enum bool { Yes }`, `func id<null>(any v): any { return v; }`} {
		t.Run(source, func(t *testing.T) {
			p := parser.New(lexer.New(source))
			p.ParseProgram()
			if len(p.Errors()) == 0 {
				t.Fatal("keyword type name accepted as a declaration name")
			}
		})
	}
}

func TestParserAcceptsNamesThatOnlyResembleBuiltinTypes(t *testing.T) {
	for _, source := range []string{
		`class Range {}`,
		`class String {}`,
		`interface List {}`,
		`enum Bool { Yes, No }`,
		`type Strings = list<string>;`,
		`type Number = int|float;`,
		`class Box<T implements string|int> {}`,
		`func f<T int|float>(T v): T { return v; }`,
	} {
		t.Run(source, func(t *testing.T) {
			p := parser.New(lexer.New(source))
			p.ParseProgram()
			if errs := p.Errors(); len(errs) != 0 {
				t.Fatalf("unexpected errors: %v", errs)
			}
		})
	}
}
