package lower

import (
	"geblang/internal/ast"
	"geblang/internal/transpiler/types"
)

func lowerListMutator(l *Lowerer, sel *ast.SelectorExpression, ty *types.Type, args []ast.CallArgument) bool {
	name := sel.Name.Value
	if !listMutatorArityOK(name, len(args)) {
		return false
	}
	if name == "sort" && !isOrderedElemKind(ty.Elem) {
		l.errAt(sel.Token.Line, sel.Token.Column,
			"the transpiler can only sort lists of int, float, or string without a comparator",
			"provide an ordered element type or sort in Geblang via a comparator (deferred)")
		l.w.WriteString("nil")
		return true
	}
	if name == "remove" && !isComparableElemKind(ty.Elem) {
		l.errAt(sel.Token.Line, sel.Token.Column,
			"the transpiler can only remove from lists with a comparable element type",
			"remove relies on Go equality; use removeAt with an index instead")
		l.w.WriteString("nil")
		return true
	}
	l.Module.AddImport(types.OrderedDictImport)
	switch name {
	case "remove", "sort":
		fn := map[string]string{"remove": "ListRemove", "sort": "ListSort"}[name]
		l.w.WriteString("transpilert." + fn + "(")
		l.lowerExpression(sel.Object)
		if name == "remove" {
			l.w.WriteString(", ")
			l.lowerValueAs(ty.Elem, args[0].Value)
		}
		l.w.WriteString(")")
		return true
	}
	if name == "takeFirst" || name == "takeLast" || name == "takeAt" {
		l.requireUncaughtHandler()
	}
	l.lowerExpression(sel.Object)
	l.w.WriteString("." + listMutatorMethods[name] + "(")
	switch name {
	case "push", "prepend", "unshift":
		l.lowerValueAs(ty.Elem, args[0].Value)
	case "removeAt", "takeAt":
		l.emitListIndex(args[0].Value)
	case "insert":
		l.emitListIndex(args[0].Value)
		l.w.WriteString(", ")
		l.lowerValueAs(ty.Elem, args[1].Value)
	}
	l.w.WriteString(")")
	return true
}

var listMutatorMethods = map[string]string{
	"push": "Push", "pop": "Pop", "shift": "Shift", "prepend": "Prepend", "unshift": "Unshift",
	"insert": "Insert", "removeAt": "RemoveAt", "reverse": "Reverse",
	"takeFirst": "TakeFirst", "takeLast": "TakeLast", "takeAt": "TakeAt",
}

func listMutatorArityOK(name string, n int) bool {
	switch name {
	case "push", "prepend", "unshift", "removeAt", "remove":
		return n == 1
	case "pop", "shift", "reverse", "takeFirst", "takeLast":
		return n == 0
	case "takeAt":
		return n == 1
	case "insert":
		return n == 2
	case "sort":
		return n == 0 || n == 1
	case "sortBy":
		return n == 1 || n == 2
	}
	return false
}

func isOrderedElemKind(t *types.Type) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case types.KindInt, types.KindFloat, types.KindString:
		return true
	}
	return false
}

func isComparableElemKind(t *types.Type) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case types.KindInt, types.KindFloat, types.KindString, types.KindBool:
		return true
	}
	return false
}
