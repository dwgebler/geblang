package runtime

import (
	"strings"
	"testing"

	"geblang/internal/ast"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

// fakeTypes knows B extends A, a type parameter T, and Inv whose __invoke is func(int): string.
type fakeTypes struct{}

func (fakeTypes) Nominal(target, actual *ast.TypeRef) (bool, bool) {
	tn, an := target.Name, actual.Name
	if tn == "T" || an == "T" {
		return true, true
	}
	nominal := map[string]bool{"A": true, "B": true, "Inv": true, "Plain": true}
	if !nominal[tn] && !nominal[an] {
		return false, false
	}
	return tn == an || (tn == "A" && an == "B"), true
}

func (fakeTypes) InvokeShape(class *ast.TypeRef) (CallableShape, bool) {
	if class.Name != "Inv" {
		return CallableShape{}, false
	}
	return CallableShape{Known: true, Params: []SignatureParam{{Type: mustType("int")}}, Return: mustType("string")}, true
}

func mustType(src string) *ast.TypeRef {
	ref, err := parser.ParseTypeRef(src)
	if err != nil {
		panic(err)
	}
	return ref
}

func TestTypeAssignableFollowsArgumentRules(t *testing.T) {
	cases := []struct {
		target, actual string
		want           bool
	}{
		{"int", "int", true},
		{"decimal", "int", false},
		{"float", "int", false},
		{"int", "decimal", false},
		{"any", "string", true},
		{"string", "any", true},
		{"?int", "int", true},
		{"int", "?int", false},
		{"int | string", "string", true},
		{"int", "int | string", false},
		{"A", "B", true},
		{"B", "A", false},
		{"list<A>", "list<B>", true},
		{"list<B>", "list<A>", false},
		{"list<int>", "int[]", true},
		{"iterable", "list<int>", true},
		{"T", "int", true},
		{"func", "Inv", true},
		{"func", "Plain", false},
		{"func(int): string", "Inv", true},
		{"func(string): string", "Inv", false},
		{"func(int): int", "func(int): int", true},
		{"func(int): int", "func", true},
	}
	for _, c := range cases {
		got := TypeAssignable(mustType(c.target), mustType(c.actual), fakeTypes{})

		if got != c.want {
			t.Errorf("%s <- %s: got %v, want %v", c.target, c.actual, got, c.want)
		}
	}
}

func shapeOf(t *testing.T, src string) CallableShape {
	t.Helper()
	p := parser.New(lexerFor(src))
	program := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("%s: %v", src, p.Errors())
	}
	fn := program.Statements[0].(*ast.FunctionStatement)
	return ShapeFromParameters(fn.Parameters, fn.ReturnType)
}

func TestSignatureFitsVarianceArityAndReturn(t *testing.T) {
	cases := []struct {
		sig, fn string
		want    bool
	}{
		{"func(int): int", "func f(int x): int {}", true},
		{"func(int): int", "func f(decimal x): int {}", true},
		{"func(int): int", "func f(float | decimal x): int {}", false},
		{"func(list<int>): int", "func f(list<decimal> x): int {}", false},
		{"func(decimal): int", "func f(int x): int {}", false},
		{"func(): decimal", "func f(): int {}", false},
		{"func(): int", "func f(): decimal {}", false},
		{"func(B): A", "func f(A x): B {}", true},
		{"func(A): A", "func f(B x): A {}", false},
		{"func(int): B", "func f(int x): A {}", false},
		{"func(int)", "func f(int x): string {}", true},
		{"func(int): void", "func f(int x): int {}", true},
		{"func(int): int", "func f(int x): void {}", false},
		{"func(int): int", "func f(int x) {}", true},
		{"func(int, int): int", "func f(any x, any y) {}", true},
		{"func(int): int", "func f(int x, int y): int {}", false},
		{"func(int, int): int", "func f(int x): int {}", false},
		{"func(int): int", "func f(int x, string sep = \",\"): int {}", true},
		{"func(int, int, int): int", "func f(int... xs): int {}", true},
		{"func(int, string): int", "func f(int a, string... rest): int {}", true},
		{"func(int, int): int", "func f(int a, string... rest): int {}", false},
		{"func(): int", "func f(int... xs): int {}", true},
		{"func(?int): int", "func f(int x): int {}", false},
		{"func(int): ?int", "func f(int x): int {}", true},
		{"func(func(A): int): int", "func f(func(B): int g): int {}", true},
		{"func(func(B): int): int", "func f(func(A): int g): int {}", false},
	}
	for _, c := range cases {
		got := SignatureFits(mustType(c.sig), shapeOf(t, c.fn), fakeTypes{})

		if got != c.want {
			t.Errorf("%s <- %s: got %v, want %v", c.sig, strings.TrimSuffix(c.fn, " {}"), got, c.want)
		}
	}
}

func TestSignatureFitsAcceptsUnknownShapes(t *testing.T) {
	got := SignatureFits(mustType("func(int): int"), CallableShape{}, nil)

	if !got {
		t.Fatal("a callable with no declared signature should fit")
	}
}

func lexerFor(src string) *lexer.Lexer {
	return lexer.New(src)
}
