package semantic

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/runtime"
)

// namesType reports an expression that spells a type, so its .type is never a field.
func (a *Analyzer) namesType(object ast.Expression) bool {
	if _, imported := a.importedClassName(object); imported {
		return true
	}
	ident, ok := object.(*ast.Identifier)
	if !ok || a.importedNames[ident.Value] {
		return false
	}
	// A parameter or local may have the name of a class.
	for _, scope := range a.scopes[1:] {
		if _, bound := scope[ident.Value]; bound {
			return false
		}
	}
	return a.declaresType(ident.Value)
}

func (a *Analyzer) declaresType(name string) bool {
	_, class := a.classes[name]
	_, iface := a.interfaces[name]
	_, enum := a.enums[name]
	_, alias := a.aliases[name]
	return class || iface || enum || alias || a.typeParamScope[name] > 0 || runtime.IsBuiltinTypeName(strings.ToLower(name))
}

// lacksTypeField reports that object.type is certainly the type of object and not a field of that name.
func (a *Analyzer) lacksTypeField(object ast.Expression) bool {
	if _, interpolated := object.(*ast.InterpolatedString); interpolated || a.namesType(object) || a.nativeCallReturnsType(object) {
		return true
	}
	if recv := a.expressionTypeName(object); len(recv.union) > 0 {
		return a.typeLacksTypeField(recv)
	}
	if recv := a.receiverTypeName(object); recv.known {
		return a.typeLacksTypeField(recv)
	}
	if recv, certain := a.certainReceiver(object); certain {
		return a.typeLacksTypeField(recv)
	}
	return a.typeValueReceiver(object)
}

func (a *Analyzer) typeLacksTypeField(t typeInfo) bool {
	if len(t.union) > 0 {
		for _, member := range t.union {
			if !a.typeLacksTypeField(member) {
				return false
			}
		}
		return true
	}
	if _, enum := a.enums[t.name]; enum || t.name == "func" || t.name == "null" || a.enumType != nil && a.enumType(t.name) {
		return true
	}
	switch a.staticKind(t.name) {
	case "primitive", "type", "handle", "native":
		return true
	case "class":
		if a.unknownField != nil {
			unknown, inSubclass := a.unknownField(t.name, "type", "")
			return unknown && !inSubclass
		}
	}
	return false
}
