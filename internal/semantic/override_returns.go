package semantic

import (
	"strings"

	"geblang/internal/ast"
)

type overriddenMethod struct {
	owner  string
	method methodInfo
}

// validateOverrideReturns errors when a method's return type does not fit the supertype method it overrides.
func (a *Analyzer) validateOverrideReturns(stmts []ast.Statement) {
	for _, stmt := range stmts {
		class := classStatement(stmt)
		if class == nil || class.Name == nil {
			continue
		}
		info, ok := a.classes[class.Name.Value]
		if !ok || info.decorated {
			continue
		}
		for _, member := range class.Members {
			fn, ok := member.(*ast.FunctionStatement)
			if !ok || fn.Name == nil || fn.Name.Value == class.Name.Value {
				continue
			}
			child := a.methodInfoFromFunction(fn)
			if !overrideComparable(child) {
				continue
			}
			parents := a.overriddenMethods(info, fn.Static, child)
			// A supertype whose overloads differ only in return type needs just one of them to fit.
			fits := map[string]bool{}
			for _, parent := range parents {
				fits[parent.owner] = fits[parent.owner] || a.returnOverrides(parent.method.returnType, child.returnType)
			}
			for _, parent := range parents {
				if !fits[parent.owner] {
					fits[parent.owner] = true
					a.errorAt(fn.Name.Token, "method %s.%s returns %s but overrides %s.%s, which returns %s", class.Name.Value, fn.Name.Value, declaredReturn(child.returnType), parent.owner, fn.Name.Value, declaredReturn(parent.method.returnType))
				}
			}
		}
	}
}

// overrideComparable excludes methods whose call result is not their declared return, or that bind their own type parameters.
func overrideComparable(m methodInfo) bool {
	return !m.wraps && !m.async && !m.generator && len(m.typeParams) == 0
}

func declaredReturn(t typeInfo) string {
	if !declaresType(t) {
		return "no declared type"
	}
	return t.display()
}

func declaresType(t typeInfo) bool {
	return t.known || len(t.union) > 0 || len(t.intersection) > 0
}

// returnOverrides is the covariant return rule shared by overrides and interface implementations.
func (a *Analyzer) returnOverrides(parent, child typeInfo) bool {
	// Callers of a void method ignore its result, so any override return fits.
	if !declaresType(parent) || isAnyType(parent) || (parent.known && parent.name == "void") {
		return true
	}
	if !declaresType(child) || isAnyType(child) {
		// A bare name declared nowhere here may be an unbound type parameter, which any value fits.
		return len(parent.union) == 0 && len(parent.args) == 0 && !strings.Contains(parent.name, ".") && !a.declaresTypeHere(parent.name)
	}
	strict := a.strictNumerics
	a.strictNumerics = true
	defer func() { a.strictNumerics = strict }()
	if len(child.union) > 0 {
		for _, member := range child.union {
			if !a.returnOverrides(parent, member) {
				return false
			}
		}
		return true
	}
	if len(parent.union) > 0 {
		return a.unionAccepts(parent.union, child)
	}
	if child.name == "null" {
		return parent.nullable
	}
	if child.nullable && !parent.nullable {
		return false
	}
	return a.isAssignable(parent, child)
}

// overriddenMethods returns the nearest ancestor method with child's parameters, else the matching interface methods the class inherits or defaults it replaces.
func (a *Analyzer) overriddenMethods(class classInfo, static bool, child methodInfo) []overriddenMethod {
	key := strings.ToLower(child.name)
	params := child.parameterKey()
	if found := a.ancestorOverridden(class, static, key, params); found != nil {
		return found
	}
	if static {
		return nil
	}
	var out []overriddenMethod
	bindings, typeParams := map[string]typeInfo{}, map[string]bool{}
	for current, own, seen := class, true, map[string]bool{}; !seen[current.name]; own = false {
		seen[current.name] = true
		for i, iface := range current.implements {
			var args []*ast.TypeRef
			if i < len(current.implementsArgs) {
				args = current.implementsArgs[i]
			}
			out = append(out, a.interfaceOverridden(iface, args, bindings, typeParams, key, params, !own, map[string]bool{})...)
		}
		parent, ok := a.classes[current.parent]
		if !ok {
			break
		}
		bindings, typeParams = a.bindParent(parent, current.parentArgs, bindings, typeParams)
		current = parent
	}
	return out
}

func (a *Analyzer) ancestorOverridden(class classInfo, static bool, key, params string) []overriddenMethod {
	bindings, typeParams := map[string]typeInfo{}, map[string]bool{}
	current := class
	for seen := map[string]bool{class.name: true}; current.parent != ""; {
		parent, ok := a.classes[current.parent]
		if !ok {
			if len(typeParams) > 0 {
				return nil
			}
			return a.importedOverridden(current.parent, current.parentArgs, static, key, params)
		}
		if seen[parent.name] {
			return nil
		}
		if parent.decorated {
			return []overriddenMethod{}
		}
		seen[parent.name] = true
		bindings, typeParams = a.bindParent(parent, current.parentArgs, bindings, typeParams)
		methods := parent.methods[key]
		if static {
			methods = parent.statics[key]
		}
		var out []overriddenMethod
		for _, method := range methods {
			if method.name == parent.name {
				continue
			}
			bound := applyOverloadBindings(method, bindings, typeParams)
			if bound.parameterKey() != params {
				continue
			}
			if !overrideComparable(method) || mentionsUnbound(bound.returnType, bindings, typeParams) {
				return []overriddenMethod{}
			}
			out = append(out, overriddenMethod{owner: parent.name, method: bound})
		}
		if out != nil {
			return out
		}
		current = parent
	}
	return nil
}

func (a *Analyzer) bindParent(parent classInfo, args []*ast.TypeRef, outer map[string]typeInfo, outerParams map[string]bool) (map[string]typeInfo, map[string]bool) {
	bindings, typeParams := map[string]typeInfo{}, map[string]bool{}
	for i, name := range parent.typeParams {
		lower := strings.ToLower(name)
		typeParams[lower] = true
		if i >= len(args) || args[i] == nil {
			continue
		}
		arg := a.typeInfoFromRef(args[i])
		if mentionsUnbound(arg, outer, outerParams) {
			continue
		}
		if bound, ok := substituteTypeParam(arg, outer, outerParams); ok {
			bindings[lower] = bound
		}
	}
	return bindings, typeParams
}

func (a *Analyzer) interfaceOverridden(name string, args []*ast.TypeRef, outer map[string]typeInfo, outerParams map[string]bool, key, params string, abstract bool, seen map[string]bool) []overriddenMethod {
	if seen[name] {
		return nil
	}
	seen[name] = true
	iface, ok := a.interfaces[name]
	if !ok {
		if len(outerParams) > 0 || a.classMethodSigs == nil {
			return nil
		}
		return a.importedOverridden(name, args, false, key, params)
	}
	bindings, typeParams := map[string]typeInfo{}, map[string]bool{}
	for i, param := range iface.typeParams {
		lower := strings.ToLower(param)
		typeParams[lower] = true
		if i < len(args) && args[i] != nil {
			arg := a.typeInfoFromRef(args[i])
			if bound, ok := substituteTypeParam(arg, outer, outerParams); ok && !mentionsUnbound(arg, outer, outerParams) {
				bindings[lower] = bound
			}
		}
	}
	candidates := iface.defaultMethods[key]
	if abstract {
		candidates = append(append([]methodInfo(nil), iface.methods[key]...), candidates...)
	}
	var out []overriddenMethod
	for _, method := range candidates {
		bound := applyOverloadBindings(method, bindings, typeParams)
		if bound.parameterKey() == params && overrideComparable(method) && !mentionsUnbound(bound.returnType, bindings, typeParams) {
			out = append(out, overriddenMethod{owner: iface.name, method: bound})
		}
	}
	for i, parent := range iface.parents {
		var parentArgs []*ast.TypeRef
		if i < len(iface.parentArgs) {
			parentArgs = iface.parentArgs[i]
		}
		out = append(out, a.interfaceOverridden(parent, parentArgs, bindings, typeParams, key, params, abstract, seen)...)
	}
	return out
}

// importedOverridden resolves a supertype from another module through the cross-module signature resolvers.
func (a *Analyzer) importedOverridden(name string, args []*ast.TypeRef, static bool, key, params string) []overriddenMethod {
	resolve := a.classMethodSigs
	if static {
		resolve = a.staticMethodSigs
	}
	if resolve == nil {
		return nil
	}
	sigs, ok := resolve(name, key, args)
	if !ok {
		return nil
	}
	var out []overriddenMethod
	for _, sig := range sigs {
		if sig.Static != static || len(sig.TypeParams) > 0 {
			continue
		}
		method := methodInfo{name: key, returnType: a.typeInfoFromRef(sig.Declared)}
		for _, param := range sig.Params {
			method.parameters = append(method.parameters, a.typeInfoFromRef(param))
		}
		if method.parameterKey() != params {
			continue
		}
		if sig.Wraps || sig.Declared == nil {
			return []overriddenMethod{}
		}
		out = append(out, overriddenMethod{owner: name, method: method})
	}
	return out
}

// mentionsUnbound reports a type naming a type parameter that has no binding, which cannot be compared.
func mentionsUnbound(t typeInfo, bindings map[string]typeInfo, typeParams map[string]bool) bool {
	lower := strings.ToLower(t.name)
	if _, bound := bindings[lower]; typeParams[lower] && !bound {
		return true
	}
	for _, group := range [][]typeInfo{t.args, t.union, t.intersection} {
		for _, member := range group {
			if mentionsUnbound(member, bindings, typeParams) {
				return true
			}
		}
	}
	return false
}
