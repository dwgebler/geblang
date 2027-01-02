package semantic

import (
	"slices"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
)

// certainReceiver types a value whose run-time type is exactly the result, never a subtype: a built-in value, an object the runtime made, or an instance constructed here.
func (a *Analyzer) certainReceiver(expr ast.Expression) (typeInfo, bool) {
	switch e := expr.(type) {
	case *ast.CallExpression:
		return a.certainCallResult(e)
	case *ast.Identifier:
		if bound, ok := a.lookup(e.Value); ok && bound.certain != nil {
			// A narrowed binding is no longer the type its declaration recorded.
			return *bound.certain, !bound.known || bound.name == bound.certain.name
		}
	case *ast.IndexExpression:
		if elem, ok := a.elementType(e); ok {
			return certainBuiltin(elem)
		}
	}
	return certainBuiltin(a.expressionTypeName(expr))
}

// declaredMethodResult types a call of a method, or a let holding its result, by the built-in type the method declares and no reachable override changes.
func (a *Analyzer) declaredMethodResult(expr ast.Expression) (typeInfo, bool) {
	if !a.missingMethodReports {
		return typeInfo{}, false
	}
	return certainBuiltin(a.receiverTypeName(expr))
}

// constructedHere is the class of a never-reassigned typed variable initialised by constructing exactly its declared class, else nil.
func (a *Analyzer) constructedHere(stmt *ast.DeclarationStatement, declared typeInfo) *typeInfo {
	call, ok := stmt.Value.(*ast.CallExpression)
	if !ok || !a.missingMethodReports || a.reassignedNames[stmt.Name.Value] {
		return nil
	}
	class, ok := a.constructedClass(call)
	if !ok || class.name != declared.name {
		return nil
	}
	return &class
}

func (a *Analyzer) certainCallResult(call *ast.CallExpression) (typeInfo, bool) {
	if class, ok := a.constructedClass(call); ok {
		return class, true
	}
	if len(call.TypeArguments) > 0 || !plainPositionalCall(call) {
		return typeInfo{}, false
	}
	if result, ok := a.nativeCallResult(call); ok {
		return a.certainNative(result)
	}
	selector, ok := call.Callee.(*ast.SelectorExpression)
	if !ok {
		return a.certainDeclaredResult(call)
	}
	if selector.Name == nil || selector.Optional || selector.Parenthesized {
		return typeInfo{}, false
	}
	if ident, ok := selector.Object.(*ast.Identifier); ok && a.moduleAliases[ident.Value] {
		return a.certainDeclaredResult(call)
	}
	if _, static := a.staticClassReceiver(selector.Object); static {
		return a.certainDeclaredResult(call)
	}
	recv, ok := a.certainReceiver(selector.Object)
	if !ok || recv.nullable {
		return typeInfo{}, false
	}
	if _, builtin := certainBuiltin(recv); builtin {
		return certainPrimitiveMethodResult(recv.name, selector.Name.Value)
	}
	if _, isNative := a.certainNative(recv); isNative {
		result, ok := a.nativeClassMethodResult(recv, call, selector.Name.Value)
		if !ok {
			return typeInfo{}, false
		}
		return a.certainNative(result)
	}
	if a.classMethodSigs == nil {
		return typeInfo{}, false
	}
	sigs, ok := a.classMethodSigs(recv.name, strings.ToLower(selector.Name.Value), a.methodReceiverArgs(recv))
	if !ok {
		return typeInfo{}, false
	}
	result, ok := a.agreedReturn(sigs, len(call.Arguments))
	if !ok {
		return typeInfo{}, false
	}
	return certainBuiltin(result)
}

// constructedClass types a call that constructs an instance of a source class or of an exactly catalogued native one.
func (a *Analyzer) constructedClass(call *ast.CallExpression) (typeInfo, bool) {
	if ident, ok := call.Callee.(*ast.Identifier); ok {
		if _, ok := a.unshadowedClass(ident.Value); ok {
			return a.expressionTypeName(call), true
		}
	}
	if class, ok := a.importedConstructorType(call); ok {
		return class, true
	}
	if !a.missingMethodReports {
		return typeInfo{}, false
	}
	class := a.nativeConstruction(call)
	_, exact := a.nativeClassMembers(class.name)
	return class, class.known && exact
}

// certainDeclaredResult types a call by its callee's declared return, which only a built-in type or a function that always constructs its own class makes exact.
func (a *Analyzer) certainDeclaredResult(call *ast.CallExpression) (typeInfo, bool) {
	result, ok := a.callResultType(call, true)
	if !ok {
		return typeInfo{}, false
	}
	if builtin, ok := certainBuiltin(result); ok {
		return builtin, true
	}
	if a.typeParamScope[result.name] > 0 || !a.isClassName(result.name) {
		return typeInfo{}, false
	}
	if !a.alwaysConstructsResult(call.Callee) {
		return typeInfo{}, false
	}
	result.nullable = false
	return result, true
}

// alwaysConstructsResult reports whether every overload of the module function callee names constructs exactly its declared class.
func (a *Analyzer) alwaysConstructsResult(callee ast.Expression) bool {
	qualifier, name := "", ""
	switch callee := callee.(type) {
	case *ast.Identifier:
		name = callee.Value
	case *ast.SelectorExpression:
		ident, ok := callee.Object.(*ast.Identifier)
		if !ok || !a.moduleAliases[ident.Value] {
			return false
		}
		qualifier, name = ident.Value, callee.Name.Value
	}
	key := qualifier + "." + name
	if known, ok := a.constructingFunctions[key]; ok {
		return known
	}
	var sigs []MethodSignature
	if qualifier == "" && len(a.functions[strings.ToLower(name)]) > 0 {
		sigs, _ = ModuleCallSignatures(a.program, name)
	} else if a.moduleFuncSigs != nil {
		sigs, _ = a.moduleFuncSigs(qualifier, name)
	}
	constructs := len(sigs) > 0 && !slices.ContainsFunc(sigs, func(sig MethodSignature) bool { return sig.constructs == nil || !sig.constructs() })
	if a.constructingFunctions == nil {
		a.constructingFunctions = map[string]bool{}
	}
	a.constructingFunctions[key] = constructs
	return constructs
}

func certainBuiltin(t typeInfo) (typeInfo, bool) {
	if !t.known || t.classValue || len(t.union) > 0 || len(t.intersection) > 0 {
		return typeInfo{}, false
	}
	_, ok := native.PrimitiveMethods[t.name]
	return t, ok
}

// certainNative keeps a type the runtime itself produced: a built-in one or a native class with a complete method table.
func (a *Analyzer) certainNative(t typeInfo) (typeInfo, bool) {
	if builtin, ok := certainBuiltin(t); ok {
		return builtin, true
	}
	_, ok := a.certainNativeMembers(t.name)
	return t, ok
}

// certainNativeMembers is nativeClassMembers plus the native value types, which only a value the runtime made is sure to be.
func (a *Analyzer) certainNativeMembers(name string) (map[string]bool, bool) {
	if members, ok := a.nativeClassMembers(name); ok {
		return members, true
	}
	methods, ok := native.ValueTypeMethods(a.canonicalNativeType(name))
	if !ok {
		return nil, false
	}
	members := make(map[string]bool, len(methods))
	for _, method := range methods {
		members[strings.ToLower(method)] = true
	}
	return members, true
}

// certainPrimitiveMethodResult is the built-in type every catalogued form of a method returns; element types are not kept.
func certainPrimitiveMethodResult(typeName, method string) (typeInfo, bool) {
	doc, ok := native.PrimitiveMethodDocs(typeName)[method]
	if !ok {
		return typeInfo{}, false
	}
	base := ""
	for _, result := range doc.SignatureResults() {
		result = strings.TrimSpace(result)
		if open := strings.IndexByte(result, '<'); open > 0 && strings.HasSuffix(result, ">") && !strings.ContainsAny(result, "|&") {
			result = result[:open]
		}
		if base != "" && result != base {
			return typeInfo{}, false
		}
		base = result
	}
	return certainBuiltin(typeInfo{name: base, known: true})
}
