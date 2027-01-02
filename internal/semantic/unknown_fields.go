package semantic

import (
	"geblang/internal/ast"
	"geblang/internal/native"
)

// SetUnknownFieldResolver installs the lookup that tells a member no class of a receiver declares, and whether a subclass may. Call before Analyze.
func (a *Analyzer) SetUnknownFieldResolver(fn func(className, member, hook string) (unknown, inSubclass bool)) {
	a.unknownField = fn
}

// SetResultOverrideResolver installs the lookup for a subclass method that does not return the built-in type its parent's declares. Call before Analyze.
func (a *Analyzer) SetResultOverrideResolver(fn func(className, methodLower, result string) bool) {
	a.resultOverridden = fn
}

// checkUnknownField reports a field the receiver's class does not declare and hook does not supply; a run leaves it until the line is reached.
func (a *Analyzer) checkUnknownField(selector *ast.SelectorExpression, hook string) {
	if !a.missingMethodReports || !a.methodChecks || a.unknownField == nil || selector.Name == nil || selector.Optional || selector.Name.Value == "type" {
		return
	}
	recv, certain := a.certainReceiver(selector.Object)
	if !certain {
		recv = a.receiverTypeName(selector.Object)
	}
	if !recv.known || recv.classValue || namesClassItself(selector.Object, recv.name) || a.typeParamScope[recv.name] > 0 {
		return
	}
	tok, name := selector.Name.Token, selector.Name.Value
	if a.staticKind(recv.name) == "primitive" {
		if !primitiveMember(recv.name, name) {
			a.errorAt(tok, "%s has no field %s", recv.name, name)
		}
		return
	}
	unknown, inSubclass := a.unknownField(recv.name, name, hook)
	switch {
	case !unknown:
	case certain || a.enumType != nil && a.enumType(recv.name):
		a.errorAt(tok, "%s has no field %s", recv.name, name)
	case !a.missingMemberWarnings:
	case isSelfReceiver(selector.Object):
		a.warningAt(tok, "%s has no field %s; declare it in the class if only subclasses define it", recv.name, name)
	case !inSubclass:
		a.warningAt(tok, "%s has no field %s", recv.name, name)
	}
}

// primitiveMember reports a name that reads from a built-in value: a method, or the length both runtimes answer.
func primitiveMember(typeName, name string) bool {
	if name == "length" {
		switch typeName {
		case "string", "bytes", "list", "dict", "set":
			return true
		}
	}
	return native.IsPrimitiveMethod(typeName, name)
}
