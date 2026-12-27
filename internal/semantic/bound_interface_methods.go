package semantic

import (
	"slices"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/token"
	"geblang/internal/typealias"
)

// implementer is a class or enum with one entry of its implements clause.
type implementer struct {
	kind, name string
	pos        token.Token
	iface      string
	args       []*ast.TypeRef
	// written are the methods of a name as declared, bound with what the extends clauses give an inherited one.
	written, bound func(name string) []methodInfo
	// openReturns leaves the return types of a decorated class unchecked.
	openReturns bool
}

// requiredMethod is an interface's method as declared, and with the types of the implements clause.
type requiredMethod struct {
	iface          string
	written, bound methodInfo
	bindings       map[string]typeInfo
	params         map[string]bool
}

// checkImplements reports the interface methods that by lacks, or implements with another return type.
func (a *Analyzer) checkImplements(by implementer) {
	required := a.requiredMethods(by.iface, by.args, nil, nil, map[string]bool{})
	sameNames := func(method requiredMethod) bool {
		return slices.ContainsFunc(by.written(method.written.name), func(actual methodInfo) bool { return a.methodCompatible(method.written, actual) })
	}
	usesClause := !by.openReturns && slices.ContainsFunc(required, func(method requiredMethod) bool { return !sameNames(method) })
	for _, method := range required {
		wrong, implemented := a.clauseImplementation(method, by.bound(method.written.name))
		generic := method.written.signatureKey() != method.bound.signatureKey()
		if usesClause && generic && wrong != nil {
			a.errorAt(wrong.pos, "method %s.%s returns %s but overrides %s.%s, which returns %s", by.name, wrong.name, declaredReturn(wrong.returnType), method.iface, method.written.name, declaredReturn(method.bound.returnType))
			continue
		}
		if !implemented && !sameNames(method) {
			a.errorAt(by.pos, "%s %s implements %s but is missing compatible method %s%s", by.kind, by.name, by.iface, method.written.name, method.written.signatureKey())
		}
	}
}

// clauseImplementation finds the method that implements required with the types of the clause; wrong is one whose return type does not fit.
func (a *Analyzer) clauseImplementation(required requiredMethod, methods []methodInfo) (wrong *methodInfo, implemented bool) {
	for _, actual := range methods {
		actual = a.withExpandedSignatures(actual)
		if !sameParameters(required.bound, actual) {
			continue
		}
		if !overrideComparable(actual) || mentionsUnbound(required.bound.returnType, required.bindings, required.params) || a.returnOverrides(required.bound.returnType, actual.returnType) {
			return nil, true
		}
		if wrong == nil {
			wrong = &actual
		}
	}
	return wrong, false
}

func (a *Analyzer) withExpandedSignatures(method methodInfo) methodInfo {
	expand := func(info typeInfo) typeInfo {
		if info.signature != nil {
			info.signature = typealias.Expand(info.signature, a.localAlias)
		}
		return info
	}
	method.parameters = slices.Clone(method.parameters)
	for i, param := range method.parameters {
		method.parameters[i] = expand(param)
	}
	method.returnType = expand(method.returnType)
	return method
}

func (a *Analyzer) localAlias(name string) (string, bool) {
	alias, ok := a.aliasRefs[strings.ToLower(name)]
	if !ok {
		return "", false
	}
	return alias.Type.String(), true
}

// requiredMethods lists the abstract methods of an interface and its parents with the types that args gives them.
func (a *Analyzer) requiredMethods(name string, args []*ast.TypeRef, outer map[string]typeInfo, outerParams, seen map[string]bool) []requiredMethod {
	iface, ok := a.interfaces[name]
	if !ok || seen[name] {
		return nil
	}
	seen[name] = true
	bindings, params := a.clauseBindings(iface.typeParams, args, outer, outerParams)
	var out []requiredMethod
	for i, parent := range iface.parents {
		out = append(out, a.requiredMethods(parent, clauseArgs(iface.parentArgs, i), bindings, params, seen)...)
	}
	for _, overloads := range iface.methods {
		for _, method := range overloads {
			out = append(out, requiredMethod{iface: iface.name, written: method, bound: a.boundMethod(method, bindings, params), bindings: bindings, params: params})
		}
	}
	return out
}

// boundClassMethods is classMethods with the types that the extends clauses give the inherited ones.
func (a *Analyzer) boundClassMethods(class classInfo, name string) []methodInfo {
	key := strings.ToLower(name)
	var methods []methodInfo
	bindings, params := map[string]typeInfo{}, map[string]bool{}
	declared, visited := map[string]bool{}, map[string]bool{}
	for !visited[class.name] {
		visited[class.name] = true
		var own []methodInfo
		for _, method := range class.overloads(key, false) {
			if method = a.boundMethod(method, bindings, params); !declared[method.parameterKey()] {
				own = append(own, method)
			}
		}
		for _, method := range own {
			declared[method.parameterKey()] = true
		}
		methods = append(methods, own...)
		parent, ok := a.classes[class.parent]
		if !ok {
			break
		}
		bindings, params = a.clauseBindings(parent.typeParams, class.parentArgs, bindings, params)
		class = parent
	}
	return methods
}

func clauseArgs(all [][]*ast.TypeRef, index int) []*ast.TypeRef {
	if index < len(all) {
		return all[index]
	}
	return nil
}

// clauseBindings binds params to a clause's arguments, which name the type parameters outerParams.
func (a *Analyzer) clauseBindings(params []string, args []*ast.TypeRef, outer map[string]typeInfo, outerParams map[string]bool) (map[string]typeInfo, map[string]bool) {
	bindings, names := map[string]typeInfo{}, map[string]bool{}
	for i, param := range params {
		names[strings.ToLower(param)] = true
		if i >= len(args) || args[i] == nil {
			continue
		}
		if arg := a.typeInfoFromRef(args[i]); !mentionsUnbound(arg, outer, outerParams) {
			bindings[strings.ToLower(param)] = a.boundType(arg, outer, outerParams)
		}
	}
	return bindings, names
}

func (a *Analyzer) boundMethod(method methodInfo, bindings map[string]typeInfo, params map[string]bool) methodInfo {
	if len(params) == 0 {
		return method
	}
	method.parameters = slices.Clone(method.parameters)
	for i, param := range method.parameters {
		method.parameters[i] = a.boundType(param, bindings, params)
	}
	method.returnType = a.boundType(method.returnType, bindings, params)
	return method
}

// boundType fills in the type parameters that have a binding and leaves the others.
func (a *Analyzer) boundType(info typeInfo, bindings map[string]typeInfo, params map[string]bool) typeInfo {
	if info.signature != nil {
		info.signature = a.substituteSignature(info.signature, bindings, params)
		return info
	}
	if bound, ok := bindings[strings.ToLower(info.name)]; ok {
		return bound.orNull(info.nullable)
	}
	each := func(types []typeInfo) []typeInfo {
		out := slices.Clone(types)
		for i, member := range out {
			out[i] = a.boundType(member, bindings, params)
		}
		return out
	}
	info.args, info.union, info.intersection = each(info.args), each(info.union), each(info.intersection)
	return info
}
