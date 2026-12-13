package parser

import (
	"testing"

	"geblang/internal/ast"
)

func TestGroupedType_RendersOnlyNeededParentheses(t *testing.T) {
	cases := []struct {
		src       string
		canonical string
	}{
		{"(func(int x): int) | string", "(func(int): int) | string"},
		{"string | func(int): int", "string | func(int): int"},
		{"string | (func(int): int) | bool", "string | (func(int): int) | bool"},
		{"(func(int): int) | (func(string): string)", "(func(int): int) | func(string): string"},
		{"(int)", "int"},
		{"(int | string) | bool", "int | string | bool"},
		{"(A | B) & C", "(A | B) & C"},
		{"A & B | C", "A & B | C"},
		{"(A & B) | string", "A & B | string"},
		{"A & (B | C)", "A & (B | C)"},
		{"(A & func(): int) | string", "(A & func(): int) | string"},
		{"(A | B) | (C | D)", "A | B | C | D"},
		{"(int | string)[]", "(int | string)[]"},
		{"?(int | string)[]", "?(int | string)[]"},
		{"(func(int): int)[]", "(func(int): int)[]"},
		{"?(func(int): int)", "?func(int): int"},
		{"func(int): (int | string)", "func(int): int | string"},
		{"list<(int | string)>", "list<int | string>"},
		{"((func(int): int) | string) & Named", "((func(int): int) | string) & Named"},
	}
	for _, tc := range cases {
		// Arrange
		ref, err := ParseTypeRef(tc.src)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.src, err)
		}

		// Act
		got := ref.String()
		again, err := ParseTypeRef(got)

		// Assert
		if got != tc.canonical {
			t.Fatalf("%q renders %q, want %q", tc.src, got, tc.canonical)
		}
		if err != nil || again.String() != got {
			t.Fatalf("%q does not round-trip: %v %q", got, err, again)
		}
	}
}

func TestGroupedType_ArraySuffixMakesListOfGroup(t *testing.T) {
	// Arrange
	ref, err := ParseTypeRef("?(int | string)[][]")

	// Act
	inner := ref.Arguments[0]

	// Assert
	if err != nil || ref.Name != "list" || !ref.Nullable || inner.Name != "list" || inner.Nullable || inner.Arguments[0].Operator != "|" {
		t.Fatalf("got %#v (%v)", ref, err)
	}
}

func TestGroupedType_ExpandedSignatureOperandsRoundTrip(t *testing.T) {
	// Arrange
	sig, _ := ParseTypeRef("func(int): int")
	listed := *sig
	listed.ListAlias = true
	refs := []*ast.TypeRef{
		{Operator: "|", Left: sig, Right: &ast.TypeRef{Name: "string"}},
		{Operator: "|", Left: &ast.TypeRef{Operator: "|", Left: &ast.TypeRef{Name: "string"}, Right: sig}, Right: &ast.TypeRef{Name: "bool"}},
		{Name: "list", ArrayForm: true, Arguments: []*ast.TypeRef{sig}},
		&listed,
	}
	want := []string{"(func(int): int) | string", "string | (func(int): int) | bool", "(func(int): int)[]", "list<func(int): int>"}
	for i, ref := range refs {
		// Act
		got := ref.String()
		parsed, err := ParseTypeRef(got)

		// Assert
		if got != want[i] {
			t.Fatalf("case %d renders %q, want %q", i, got, want[i])
		}
		if err != nil || parsed.String() != got {
			t.Fatalf("case %d %q does not round-trip: %v", i, got, err)
		}
	}
}

func TestGroupedType_TypedDeclarationAtStatementStart(t *testing.T) {
	// Arrange
	program := parseProgramOK(t, "(func(int): int) | string handler = \"x\";\n(int | string)[] mixed = [];\n")

	// Act
	first, okFirst := program.Statements[0].(*ast.DeclarationStatement)
	second, okSecond := program.Statements[1].(*ast.DeclarationStatement)

	// Assert
	if !okFirst || !okSecond {
		t.Fatalf("statements %#v", program.Statements)
	}
	if first.Type.String() != "(func(int): int) | string" || second.Type.String() != "(int | string)[]" {
		t.Fatalf("got %q and %q", first.Type.String(), second.Type.String())
	}
}
