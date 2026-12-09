package ast

import (
	"strings"

	"geblang/internal/token"
)

// CaseNameLeaves flattens a `|` union of bare (optionally dotted) names; ok is false for any other shape.
func CaseNameLeaves(ref *TypeRef) ([]*TypeRef, bool) {
	if ref == nil {
		return nil, false
	}
	if ref.Operator == "|" {
		left, ok := CaseNameLeaves(ref.Left)
		if !ok {
			return nil, false
		}
		right, ok := CaseNameLeaves(ref.Right)
		if !ok {
			return nil, false
		}
		return append(left, right...), true
	}
	if ref.Operator != "" || ref.Name == "" || ref.Nullable || len(ref.Arguments) > 0 || ref.ListAlias || ref.ArrayForm {
		return nil, false
	}
	return []*TypeRef{ref}, true
}

// NameExpression builds the identifier or selector chain a dotted name spells.
func NameExpression(tok token.Token, dotted string) Expression {
	parts := strings.Split(dotted, ".")
	ident := func(name string) *Identifier {
		t := tok
		t.Literal = name
		return &Identifier{Token: t, Value: name}
	}
	var expr Expression = ident(parts[0])
	for _, part := range parts[1:] {
		expr = &SelectorExpression{Token: tok, Object: expr, Name: ident(part)}
	}
	return expr
}
