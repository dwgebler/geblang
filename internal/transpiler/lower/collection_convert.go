package lower

import (
	"strconv"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/transpiler/types"
)

// collectionWidening returns the source type of an existing typed collection that target widens to any, else nil.
func (l *Lowerer) collectionWidening(target *types.Type, value ast.Expression) *types.Type {
	if target == nil || (target.Kind != types.KindList && target.Kind != types.KindDict && target.Kind != types.KindSet) {
		return nil
	}
	switch value.(type) {
	case *ast.ListLiteral, *ast.DictLiteral, *ast.TernaryExpression:
		return nil
	}
	src := l.inferExpressionType(value)
	if src == nil || !anyWidens(target, src) {
		return nil
	}
	return src
}

// shallowWidening reports whether only the top-level element, key or value positions widen.
func shallowWidening(target, src *types.Type) bool {
	same := func(t, s *types.Type) bool { return t.Kind == types.KindAny || sameGoShape(t, s) }
	if target.Kind == types.KindList {
		return same(target.Elem, src.Elem)
	}
	return same(target.Key, src.Key) && same(target.Value, src.Value)
}

// lowerCollectionView lowers a typed list or dict flowing into a wider (any-element) slot as a view sharing its storage.
func (l *Lowerer) lowerCollectionView(target *types.Type, value ast.Expression) bool {
	src := l.collectionWidening(target, value)
	if src == nil {
		return false
	}
	tok := exprToken(value)
	if target.Kind == types.KindSet || !shallowWidening(target, src) {
		reason := "for nested element types"
		if target.Kind == types.KindSet {
			reason = "for sets"
		}
		l.errAt(tok.Line, tok.Column,
			"--native cannot share an existing typed collection where a wider element type (any or a union) is declared "+reason,
			"declare the source with the wider type, or use 'geblang build'")
		l.lowerExpression(value)
		return true
	}
	l.Module.AddImport(types.OrderedDictImport)
	name := strconv.Quote(gbTypeString(src))
	if target.Kind == types.KindList {
		nilOK := "false"
		if src.Elem != nil && (src.Elem.Nullable || src.Elem.Kind == types.KindAny || src.Elem.Kind == types.KindNull) {
			nilOK = "true"
		}
		l.w.WriteString("transpilert.ViewList(")
		l.lowerExpression(value)
		l.w.WriteString(", " + name + ", " + nilOK + ")")
		return true
	}
	keyGo := types.ToGo(target.Key, l.Module.IntMode)
	valGo := types.ToGo(target.Value, l.Module.IntMode)
	l.Module.AddTypeImports(keyGo)
	l.Module.AddTypeImports(valGo)
	l.w.WriteString("transpilert.ViewDict[" + keyGo.Source + ", " + valGo.Source + "](")
	l.lowerExpression(value)
	l.w.WriteString(", " + name + ")")
	return true
}

// gbTypeString renders a type the way the interpreter names it in write-barrier errors.
func gbTypeString(t *types.Type) string {
	if t == nil {
		return "any"
	}
	prefix := ""
	if t.Nullable {
		prefix = "?"
	}
	switch t.Kind {
	case types.KindList, types.KindSet:
		kind := "list"
		if t.Kind == types.KindSet {
			kind = "set"
		}
		return prefix + kind + "<" + gbTypeString(t.Elem) + ">"
	case types.KindDict:
		return prefix + "dict<" + gbTypeString(t.Key) + ", " + gbTypeString(t.Value) + ">"
	case types.KindClass, types.KindInterface, types.KindEnum, types.KindTypeParam:
		name := t.Name
		if len(t.Params) > 0 {
			args := make([]string, len(t.Params))
			for i, p := range t.Params {
				args[i] = gbTypeString(p)
			}
			name += "<" + strings.Join(args, ", ") + ">"
		}
		return prefix + name
	case types.KindUnknown, types.KindAny:
		return prefix + "any"
	case types.KindNull:
		return "null"
	}
	return prefix + kindName(t.Kind)
}
