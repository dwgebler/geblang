package runtime

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/parser"
)

// BindingMatchesTypeArgPattern reports whether a stored binding equals a declared type argument whose unbound type-parameter leaves, at any depth, match anything.
func BindingMatchesTypeArgPattern(bound string, pattern *ast.TypeRef, params map[string]bool, leafEqual func(bound, written string) bool) bool {
	ref, err := parser.ParseTypeRef(bound)
	if err != nil || ref == nil {
		return false
	}
	return typeArgPatternMatches(ref, pattern, params, leafEqual)
}

func typeArgPatternMatches(bound, pattern *ast.TypeRef, params map[string]bool, leafEqual func(bound, written string) bool) bool {
	if pattern == nil || (pattern.Operator == "" && (pattern.Name == "" || pattern.Name == "any")) {
		return true
	}
	if pattern.Operator == "" && len(pattern.Arguments) == 0 && params[strings.ToLower(pattern.Name)] {
		return true
	}
	if bound == nil || bound.Operator != pattern.Operator || bound.Nullable != pattern.Nullable {
		return false
	}
	if pattern.Operator != "" {
		return typeArgPatternMatches(bound.Left, pattern.Left, params, leafEqual) && typeArgPatternMatches(bound.Right, pattern.Right, params, leafEqual)
	}
	written := pattern.Name
	if pattern.CanonicalName != "" {
		written = pattern.CanonicalName
	}
	if len(bound.Arguments) != len(pattern.Arguments) || !leafEqual(bound.Name, written) {
		return false
	}
	for i := range pattern.Arguments {
		if !typeArgPatternMatches(bound.Arguments[i], pattern.Arguments[i], params, leafEqual) {
			return false
		}
	}
	return true
}
