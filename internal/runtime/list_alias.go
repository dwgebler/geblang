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

// ExpandListAliasRef is ExpandListAliasTypeName on a parsed type, keeping its resolved identity.
func ExpandListAliasRef(ref *ast.TypeRef) *ast.TypeRef {
	if !hasListSuffix(ref) {
		return ref
	}
	return expandListAliasRef(ref)
}

func hasListSuffix(ref *ast.TypeRef) bool {
	if ref == nil {
		return false
	}
	if ref.ListAlias || ref.ArrayForm || hasListSuffix(ref.Left) || hasListSuffix(ref.Right) {
		return true
	}
	for _, arg := range ref.NestedTypes() {
		if hasListSuffix(arg) {
			return true
		}
	}
	return false
}

func expandListAliasRef(ref *ast.TypeRef) *ast.TypeRef {
	if ref == nil {
		return nil
	}
	out := *ref
	out.ArrayForm = false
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
	return out.WithSignatureMapped(expandListAliasRef).ListForm()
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
