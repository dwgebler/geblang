package parser

import (
	"testing"

	"geblang/internal/ast"
)

// shape renders a type tree with explicit grouping so the test sees the nesting, not just the text.
func shape(ref *ast.TypeRef) string {
	if ref.Operator == "" {
		return ref.String()
	}
	return "(" + shape(ref.Left) + " " + ref.Operator + " " + shape(ref.Right) + ")"
}

func TestTypeOperators_IntersectionBindsTighterThanUnion(t *testing.T) {
	cases := []struct {
		src  string
		want string
	}{
		{"A & B | int", "((A & B) | int)"},
		{"int | A & B", "(int | (A & B))"},
		{"A & B & C | D | E & F", "((A & (B & C)) | (D | (E & F)))"},
		{"A | B | C", "(A | (B | C))"},
		{"?A & B | int", "((?A & B) | int)"},
		{"list<A & B | int>", "list<A & B | int>"},
	}
	for _, tc := range cases {
		// Arrange
		ref, err := ParseTypeRef(tc.src)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.src, err)
		}

		// Act
		got := shape(ref)

		// Assert
		if got != tc.want {
			t.Fatalf("%q nests as %s, want %s", tc.src, got, tc.want)
		}
		if again, err := ParseTypeRef(ref.String()); err != nil || shape(again) != got {
			t.Fatalf("%q does not round-trip through %q", tc.src, ref.String())
		}
	}
}

func TestTypeOperators_GenericArgumentNestingUsesPrecedence(t *testing.T) {
	// Arrange
	ref, err := ParseTypeRef("list<A & B | int>")

	// Act
	got := shape(ref.Arguments[0])

	// Assert
	if err != nil || got != "((A & B) | int)" {
		t.Fatalf("argument nests as %s (%v)", got, err)
	}
}
