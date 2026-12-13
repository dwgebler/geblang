package semantic

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/token"
)

// checkIndexWrite checks a value written through an index into a list or dict whose element types the runtime enforces.
func (a *Analyzer) checkIndexWrite(target *ast.IndexExpression, value ast.Expression) {
	container, ok := a.taggedCollectionType(target.Left)
	if !ok {
		return
	}
	elem, ok := collectionElementType(container)
	if !ok || !a.concreteType(elem) {
		return
	}
	display := container.display()
	if infix, compound := value.(*ast.InfixExpression); compound && infix.Left == target {
		if infix.Operator == "??" {
			a.eachAssignedBranch(infix.Right, func(leaf ast.Expression, actual typeInfo) {
				a.checkElementWrite(elem, actual, display, tokenOfExpression(leaf))
			})
			return
		}
		a.withTyped(target, elem, func() { a.checkPrimitiveOperands(infix) })
		a.checkElementWrite(elem, a.typeWith(target, elem, value), display, tokenOfExpression(target))
		return
	}
	if container.name == "dict" && a.concreteType(container.args[0]) {
		a.eachAssignedBranch(target.Index, func(leaf ast.Expression, actual typeInfo) {
			if a.elementRejects(container.args[0], actual) {
				a.errorAt(tokenOfExpression(leaf), "cannot use %s key in %s", actual.display(), display)
			}
		})
	}
	a.eachAssignedBranch(value, func(leaf ast.Expression, actual typeInfo) {
		a.checkElementWrite(elem, actual, display, tokenOfExpression(leaf))
	})
}

func (a *Analyzer) checkElementWrite(elem, actual typeInfo, container string, tok token.Token) {
	if a.elementRejects(elem, actual) {
		a.errorAt(tok, "cannot assign %s to %s", actual.display(), container)
	}
}

// elementRejects reports a statically known value a collection slot of type elem cannot hold; element writes never widen int literals.
func (a *Analyzer) elementRejects(elem, actual typeInfo) bool {
	saved := a.strictNumerics
	a.strictNumerics = true
	defer func() { a.strictNumerics = saved }()
	if !actual.known || isAnyType(actual) {
		return false
	}
	if len(elem.union) > 0 {
		return !a.unionAccepts(elem.union, actual)
	}
	if elem.name == "any" {
		return false
	}
	if actual.name == "null" {
		return !elem.nullable
	}
	return !a.isAssignable(elem, actual)
}

// typeWith types expr while sub is read as typ.
func (a *Analyzer) typeWith(sub ast.Expression, typ typeInfo, expr ast.Expression) typeInfo {
	var result typeInfo
	a.withTyped(sub, typ, func() { result = a.expressionTypeName(expr) })
	return result
}

// withTyped runs fn while sub is read as typ.
func (a *Analyzer) withTyped(sub ast.Expression, typ typeInfo, fn func()) {
	saved := a.branchTypes
	a.branchTypes = map[ast.Expression]typeInfo{sub: typ}
	for k, v := range saved {
		if k != sub {
			a.branchTypes[k] = v
		}
	}
	defer func() { a.branchTypes = saved }()
	fn()
}

func collectionElementType(container typeInfo) (typeInfo, bool) {
	switch {
	case container.name == "list" && len(container.args) == 1:
		return container.args[0], true
	case container.name == "dict" && len(container.args) == 2:
		return container.args[1], true
	}
	return typeInfo{}, false
}

// taggedCollectionType types an index-write receiver only when its value carries runtime element tags.
func (a *Analyzer) taggedCollectionType(expr ast.Expression) (typeInfo, bool) {
	var t typeInfo
	switch e := expr.(type) {
	case *ast.Identifier:
		entry, ok := a.lookup(e.Value)
		if !ok {
			return a.importedGlobalType(e.Value)
		}
		if entry.declared != nil {
			entry = *entry.declared
		}
		if !entry.tagged {
			return typeInfo{}, false
		}
		t = entry
	case *ast.SelectorExpression:
		if global, ok := a.moduleGlobalType(e); ok {
			return global, true
		}
		if e.Optional {
			return typeInfo{}, false
		}
		t = a.expressionTypeName(e)
	case *ast.IndexExpression:
		outer, ok := a.taggedCollectionType(e.Left)
		if !ok {
			return typeInfo{}, false
		}
		if t, ok = collectionElementType(outer); !ok {
			return typeInfo{}, false
		}
	default:
		return typeInfo{}, false
	}
	t.nullable = false
	_, ok := collectionElementType(t)
	return t, ok && t.known
}

// moduleGlobalType types `mod.name` for an exported variable declared with a built-in type.
func (a *Analyzer) moduleGlobalType(sel *ast.SelectorExpression) (typeInfo, bool) {
	ident, ok := sel.Object.(*ast.Identifier)
	if !ok || sel.Name == nil || sel.Optional || !a.moduleAliases[ident.Value] {
		return typeInfo{}, false
	}
	if _, shadowed := a.lookup(ident.Value); shadowed {
		return typeInfo{}, false
	}
	return a.sourceGlobalType(a.aliasModules[ident.Value], sel.Name.Value)
}

func (a *Analyzer) importedGlobalType(local string) (typeInfo, bool) {
	qualified, ok := a.fromImports[local]
	if !ok {
		return typeInfo{}, false
	}
	dot := strings.LastIndex(qualified, ".")
	if dot < 0 {
		return typeInfo{}, false
	}
	return a.sourceGlobalType(qualified[:dot], qualified[dot+1:])
}

// sourceGlobalType skips user-named element types, which name types in the declaring module's scope.
func (a *Analyzer) sourceGlobalType(module, name string) (typeInfo, bool) {
	if a.sourceTypes == nil {
		return typeInfo{}, false
	}
	ref, ok := a.sourceTypes.globalType(module, name)
	if !ok || !builtinOnlyRef(ref) {
		return typeInfo{}, false
	}
	return a.typeInfoFromRef(ref), true
}

func builtinOnlyRef(ref *ast.TypeRef) bool {
	if ref == nil {
		return false
	}
	if ref.Operator != "" {
		return builtinOnlyRef(ref.Left) && builtinOnlyRef(ref.Right)
	}
	if !ast.IsBuiltinTypeName(ref.Name) {
		return false
	}
	for _, arg := range ref.NestedTypes() {
		if !builtinOnlyRef(arg) {
			return false
		}
	}
	return true
}

// concreteType reports a type the analyzer can judge writes against: no unknown parts or in-scope type parameters.
func (a *Analyzer) concreteType(t typeInfo) bool {
	if len(t.union) > 0 {
		for _, member := range t.union {
			if !a.concreteType(member) {
				return false
			}
		}
		return true
	}
	if !t.known || a.typeParamScope[t.name] > 0 {
		return false
	}
	for _, arg := range t.args {
		if !a.concreteType(arg) {
			return false
		}
	}
	return true
}
