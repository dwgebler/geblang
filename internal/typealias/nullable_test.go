package typealias

import (
	"testing"

	"geblang/internal/ast"
)

func TestNullableReferenceToUnionKeepsNullability(t *testing.T) {
	lookup := func(name string) (string, bool) {
		switch name {
		case "Num":
			return "int | float", true
		case "Both":
			return "A & B", true
		case "MaybeNum":
			return "?Num", true
		}
		return "", false
	}
	cases := map[string]string{
		"?Num":           "?int | ?float",
		"MaybeNum":       "?int | ?float",
		"?MaybeNum":      "?int | ?float",
		"list<MaybeNum>": "list<?int | ?float>",
		"MaybeNum[]":     "list<?int | ?float>",
		"?Both":          "?A & ?B",
		"?Num | string":  "?int | ?float | string",
	}
	for source, want := range cases {
		if got := ExpandString(source, lookup); got != want {
			t.Errorf("ExpandString(%q) = %q, want %q", source, got, want)
		}
	}
}

func TestNullableOperatorRefRendersMembersNullable(t *testing.T) {
	ref := &ast.TypeRef{Operator: "|", Nullable: true, Left: &ast.TypeRef{Name: "int"}, Right: &ast.TypeRef{Name: "null"}}
	if got := ref.String(); got != "?int | null" {
		t.Fatalf("String() = %q", got)
	}
}
