package ast

import "strings"

// IntegerLiteralTarget avoids choosing between distinct numeric union alternatives.
func IntegerLiteralTarget(ref *TypeRef) string {
	numeric := ""
	acceptsInt, ambiguous := false, false
	var visit func(*TypeRef)
	visit = func(t *TypeRef) {
		if t == nil {
			return
		}
		if t.Operator == "|" {
			visit(t.Left)
			visit(t.Right)
			return
		}
		if t.Operator != "" || t.ListAlias || len(t.Arguments) > 0 {
			return
		}
		switch strings.ToLower(t.Name) {
		case "int", "any":
			acceptsInt = true
		case "float", "decimal":
			name := strings.ToLower(t.Name)
			if numeric != "" && numeric != name {
				ambiguous = true
			}
			numeric = name
		}
	}
	visit(ref)
	if acceptsInt {
		return "int"
	}
	if ambiguous {
		return ""
	}
	return numeric
}
