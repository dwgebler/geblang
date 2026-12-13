package parser

import (
	"strings"
	"testing"

	"geblang/internal/ast"
	"geblang/internal/lexer"
)

func TestSignatureTypeRendersCanonicalAndSource(t *testing.T) {
	cases := []struct {
		src       string
		canonical string
	}{
		{"func(int a, string b): bool", "func(int, string): bool"},
		{"func(int, string): bool", "func(int, string): bool"},
		{"callable(int x)", "func(int)"},
		{"function(): void", "func(): void"},
		{"func()", "func()"},
		{"?func(int): int", "?func(int): int"},
		{"func(int): ?int", "func(int): ?int"},
		{"func(int): int | string", "func(int): int | string"},
		{"func(int): int[]", "func(int): int[]"},
		{"func(int)[]", "func(int)[]"},
		{"func(list<int> xs, func(int): bool keep): list<int>", "func(list<int>, func(int): bool): list<int>"},
		{"func(lib.Part p): dict<string, func(): int>", "func(lib.Part): dict<string, func(): int>"},
		{"list<func(int): int>", "list<func(int): int>"},
		{"dict<string, func(int, int): int>", "dict<string, func(int, int): int>"},
		{"func(T x): U", "func(T): U"},
	}
	for _, c := range cases {
		ref, err := ParseTypeRef(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		if got := ref.String(); got != c.canonical {
			t.Errorf("%s: canonical %q, want %q", c.src, got, c.canonical)
		}
		if got := ref.Source(); got != c.src {
			t.Errorf("%s: source %q", c.src, got)
		}
		again, err := ParseTypeRef(ref.String())
		if err != nil || again.String() != c.canonical {
			t.Errorf("%s: canonical form does not round-trip: %v", c.src, err)
		}
	}
}

func TestSignatureTypeStructure(t *testing.T) {
	ref, err := ParseTypeRef("?callable(int a, ?string): int | string")
	if err != nil {
		t.Fatal(err)
	}

	if !ref.Signature || !ref.Nullable || ref.Operator != "" {
		t.Fatalf("want a nullable signature, got %+v", ref)
	}
	if len(ref.Params) != 2 || ref.Params[0].String() != "int" || ref.Params[1].String() != "?string" {
		t.Fatalf("params %v", ref.Params)
	}
	if strings.Join(ref.ParamNames, ",") != "a," {
		t.Fatalf("param names %q", ref.ParamNames)
	}
	if ref.Return == nil || ref.Return.Operator != "|" {
		t.Fatalf("return should take the union, got %v", ref.Return)
	}
}

func TestSignatureTypeRejectsDefaultsAndVariadics(t *testing.T) {
	for _, src := range []string{"func(int a = 1)", "func(string... rest)"} {
		_, err := ParseTypeRef(src)

		if err == nil || !strings.Contains(err.Error(), "required parameters only") {
			t.Errorf("%s: want a required-parameters error, got %v", src, err)
		}
	}
}

func parseProgramOK(t *testing.T, src string) *ast.Program {
	t.Helper()
	p := New(lexer.New(src))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("parse errors for %q: %v", src, p.Errors())
	}
	return program
}

func TestSignatureTypeInDeclarationsAndParameters(t *testing.T) {
	cases := []struct {
		src  string
		want string
	}{
		{"func(int): int f = func(int x): int { return x; };", "func(int): int"},
		{"callable(int a): bool keep = null;", "func(int): bool"},
		{"function(string) cb;", "func(string)"},
		{"?func(): void done = null;", "?func(): void"},
		{"list<func(int): int> steps = [];", "list<func(int): int>"},
	}
	for _, c := range cases {
		program := parseProgramOK(t, c.src)

		decl, ok := program.Statements[0].(*ast.DeclarationStatement)
		if !ok {
			t.Fatalf("%s: got %T", c.src, program.Statements[0])
		}
		if decl.Type.String() != c.want {
			t.Errorf("%s: type %q, want %q", c.src, decl.Type.String(), c.want)
		}
	}

	program := parseProgramOK(t, "func apply(int a, func(int a, string b) callback, func(T): U f): bool { return true; }")
	fn := program.Statements[0].(*ast.FunctionStatement)
	if got := fn.Parameters[1].Type.String(); got != "func(int, string)" {
		t.Errorf("callback param %q", got)
	}
	if got := fn.Parameters[2].Type.String(); got != "func(T): U" {
		t.Errorf("generic param %q", got)
	}
}

func TestSignatureTypeInClassFieldsAndReturns(t *testing.T) {
	program := parseProgramOK(t, `class Box {
    func(int): int step;
    static ?callable(string) hook = null;
    func make(): func(int): int | string { return this.step; }
}`)

	class := program.Statements[0].(*ast.ClassStatement)
	var got []string
	for _, stmt := range class.Members {
		switch s := stmt.(type) {
		case *ast.DeclarationStatement:
			got = append(got, s.Type.String())
		case *ast.FunctionStatement:
			got = append(got, s.ReturnType.String())
		}
	}
	want := "func(int): int;?func(string);func(int): int | string"
	if strings.Join(got, ";") != want {
		t.Fatalf("got %q, want %q", strings.Join(got, ";"), want)
	}
}

func TestFunctionLiteralsStillParseBesideSignatureTypes(t *testing.T) {
	program := parseProgramOK(t, `let f = func(int x): int { return x; };
let g = (func(int x): int { return x * 2; })(4);
func(int): int h = (x) => x;
let ok = f instanceof func(int): int;
let c = f as func(int): int;`)

	if len(program.Statements) != 5 {
		t.Fatalf("got %d statements", len(program.Statements))
	}
	if _, ok := program.Statements[2].(*ast.DeclarationStatement); !ok {
		t.Fatalf("statement 3 is %T, want a declaration", program.Statements[2])
	}
}

func TestSignatureTypeAsGenericCallArgument(t *testing.T) {
	program := parseProgramOK(t, "let r = pick<func(int a): int, callable()>(f, g);\nlet c = a < b(c) > (d);")

	decl := program.Statements[0].(*ast.DeclarationStatement)
	call, ok := decl.Value.(*ast.CallExpression)
	if !ok {
		t.Fatalf("got %T, want a generic call", decl.Value)
	}
	if len(call.TypeArguments) != 2 || call.TypeArguments[0].String() != "func(int): int" || call.TypeArguments[1].String() != "func()" {
		t.Fatalf("type args %v", call.TypeArguments)
	}
	if _, ok := program.Statements[1].(*ast.DeclarationStatement).Value.(*ast.CallExpression); ok {
		t.Fatal("a comparison chain became a generic call")
	}
}
