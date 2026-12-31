package semantic

import (
	"geblang/internal/ast"
	"geblang/internal/native"
)

// elementType types container[index] by the element type the runtime enforces, for use as a receiver.
func (a *Analyzer) elementType(expr *ast.IndexExpression) (typeInfo, bool) {
	container, ok := a.elementContainer(expr.Left)
	if !ok || isSlice(expr) || a.instanceofOperand(expr) {
		return typeInfo{}, false
	}
	elem, ok := collectionElementType(container)
	return elem, ok && a.usableElement(elem)
}

func isSlice(expr *ast.IndexExpression) bool {
	_, ok := expr.Index.(*ast.RangeExpression)
	return ok
}

// elementContainer types a collection whose values are sure to have its declared element types.
func (a *Analyzer) elementContainer(expr ast.Expression) (typeInfo, bool) {
	if !a.missingMethodReports {
		return typeInfo{}, false
	}
	var t typeInfo
	ok := true
	switch e := expr.(type) {
	case *ast.Identifier:
		entry, bound := a.lookup(e.Value)
		if !bound {
			t, ok = a.importedGlobalType(e.Value)
			break
		}
		if entry.declared != nil {
			entry = *entry.declared
		}
		if t = entry; !entry.tagged {
			if entry.elements == nil {
				return typeInfo{}, false
			}
			t = *entry.elements
		}
	case *ast.SelectorExpression:
		if e.Optional {
			return typeInfo{}, false
		}
		if t, ok = a.moduleGlobalType(e); !ok {
			t, ok = a.expressionTypeName(e), true
		}
	case *ast.IndexExpression:
		if isSlice(e) {
			return a.elementContainer(e.Left)
		}
		t, ok = a.elementType(e)
	case *ast.CallExpression:
		if t, ok = a.collectionMethodContainer(e); !ok {
			t, ok = a.callResultType(e, true)
		}
	default:
		return typeInfo{}, false
	}
	if !ok || !t.known {
		return typeInfo{}, false
	}
	t.nullable = false
	switch t.name {
	case "list", "set":
		return t, len(t.args) == 1
	case "dict":
		return t, len(t.args) == 2
	}
	return typeInfo{}, false
}

// collectionMethodContainer types the collection a built-in method builds from its receiver's own elements.
func (a *Analyzer) collectionMethodContainer(call *ast.CallExpression) (typeInfo, bool) {
	selector, ok := call.Callee.(*ast.SelectorExpression)
	if !ok || selector.Name == nil || selector.Optional || selector.Parenthesized {
		return typeInfo{}, false
	}
	recv, ok := a.elementContainer(selector.Object)
	if !ok {
		return typeInfo{}, false
	}
	switch method := selector.Name.Value; {
	case recv.name == "list" && listMethodsKeepingElement[method]:
		return recv, true
	case recv.name == "dict" && method == "keys":
		return typeInfo{name: "list", known: true, args: recv.args[:1]}, true
	case recv.name == "dict" && method == "values":
		return typeInfo{name: "list", known: true, args: recv.args[1:]}, true
	}
	return typeInfo{}, false
}

// loopVariableTypes types the variables of a for-in loop over iterable, for use as receivers.
func (a *Analyzer) loopVariableTypes(iterable ast.Expression, names int) []typeInfo {
	if !a.missingMethodReports {
		return nil
	}
	if _, ok := iterable.(*ast.RangeExpression); ok && names == 1 {
		return a.forInBindingTypes(iterable, names)
	}
	if recv, ok := dictItemsCallReceiver(iterable); ok {
		iterable = recv
	}
	container, ok := a.elementContainer(iterable)
	if !ok {
		return nil
	}
	return loopTypes(container, names)
}

// asLoopVariable records t as the receiver type of a never-reassigned variable of a loop with this body.
func (a *Analyzer) asLoopVariable(name string, t typeInfo, body *ast.BlockStatement) typeInfo {
	var variable typeInfo
	if a.reassignedNames[name] || !a.usableElement(t) {
		return variable
	}
	// Only a type test's own branch narrows, so a tested name could hold a subclass elsewhere.
	if !instanceofOperands(body)[name] {
		variable.callResult = &t
	}
	if builtin, ok := certainBuiltin(t); ok {
		variable.certain = &builtin
	}
	switch t.name {
	case "list", "set", "dict":
		variable.elements = &t
	}
	return variable
}

func (a *Analyzer) usableElement(t typeInfo) bool {
	return t.known && !isAnyType(t) && a.concreteType(t) && a.nameableHere(t)
}

// instanceofOperand reports whether the program tests an expression written like expr with instanceof, which narrows nothing but a name.
func (a *Analyzer) instanceofOperand(expr ast.Expression) bool {
	if a.instanceofOperands == nil {
		a.instanceofOperands = instanceofOperands(a.program)
	}
	return a.instanceofOperands[expr.String()]
}

// instanceofOperands is the text of every expression tested with instanceof under root.
func instanceofOperands(root any) map[string]bool {
	operands := map[string]bool{}
	ast.Inspect(root, func(node any) {
		if infix, ok := node.(*ast.InfixExpression); ok && infix.Operator == "instanceof" {
			operands[infix.Left.String()] = true
		}
	})
	return operands
}

// checkImpossibleCast flags a cast between built-in types that fails whatever the value is.
func (a *Analyzer) checkImpossibleCast(expr *ast.CastExpression) {
	if !a.missingMethodReports || expr.Type == nil {
		return
	}
	from, ok := a.certainReceiver(expr.Value)
	if !ok || from.nullable {
		return
	}
	if to := a.typeInfoFromRef(expr.Type); to.known && native.CastNeverFits(from.name, to.name) {
		a.errorAt(expr.Token, "cannot cast %s to %s", from.name, to.name)
	}
}

// testedMember reports a field the program tests with instanceof, so it may hold a subclass where it is used.
func (a *Analyzer) testedMember(expr ast.Expression) bool {
	_, member := expr.(*ast.SelectorExpression)
	return member && a.instanceofOperand(expr)
}
