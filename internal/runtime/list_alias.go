package runtime

import (
	"math"
	"math/big"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/parser"
)

// ExpandListAliasTypeName rewrites every `T[]` in a type string to `list<T>` so string-based matchers see one spelling.
func ExpandListAliasTypeName(name string) string {
	if !strings.Contains(name, "[]") {
		return name
	}
	ref, err := parser.ParseTypeRef(name)
	if err != nil {
		return name
	}
	return expandListAliasRef(ref).String()
}

func expandListAliasRef(ref *ast.TypeRef) *ast.TypeRef {
	if ref == nil {
		return nil
	}
	out := *ref
	if ref.Operator != "" {
		out.Left, out.Right = expandListAliasRef(ref.Left), expandListAliasRef(ref.Right)
		return &out
	}
	if len(ref.Arguments) > 0 {
		out.Arguments = make([]*ast.TypeRef, len(ref.Arguments))
		for i, arg := range ref.Arguments {
			out.Arguments[i] = expandListAliasRef(arg)
		}
	}
	return out.ListForm()
}

// IntFitsFloat reports whether an int converts to a finite float.
func IntFitsFloat(v Value) bool {
	switch n := v.(type) {
	case SmallInt:
		return true
	case Int:
		f, _ := new(big.Float).SetInt(n.Value).Float64()
		return !math.IsInf(f, 0)
	}
	return false
}
