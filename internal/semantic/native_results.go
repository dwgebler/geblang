package semantic

import (
	"slices"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/parser"
)

// nativeCallResult types a native module function call, `alias.fn(...)` or a from-imported `fn(...)`, by its catalogued result.
func (a *Analyzer) nativeCallResult(call *ast.CallExpression) (typeInfo, bool) {
	module, fn, ok := a.nativeCallDoc(call)
	if !ok {
		return typeInfo{}, false
	}
	return a.catalogResult(module, fn, call)
}

// nativeCallReturnsType reports a native module function call whose catalogued result is a Type value.
func (a *Analyzer) nativeCallReturnsType(expr ast.Expression) bool {
	call, ok := expr.(*ast.CallExpression)
	if !ok {
		return false
	}
	_, fn, ok := a.nativeCallDoc(call)
	if !ok {
		return false
	}
	result, ok := a.nativeResultName(fn, call)
	return ok && result == "Type"
}

// nativeCallDoc finds the catalogue entry of a native module function call.
func (a *Analyzer) nativeCallDoc(call *ast.CallExpression) (string, native.FunctionDoc, bool) {
	var module, name string
	switch callee := call.Callee.(type) {
	case *ast.SelectorExpression:
		ident, ok := callee.Object.(*ast.Identifier)
		if !ok || callee.Name == nil || callee.Optional {
			return "", native.FunctionDoc{}, false
		}
		if module, ok = a.nativeModuleOf(ident.Value); !ok {
			return "", native.FunctionDoc{}, false
		}
		name = callee.Name.Value
	case *ast.Identifier:
		if _, shadowed := a.lookup(callee.Value); shadowed || len(a.functions[strings.ToLower(callee.Value)]) > 0 {
			return "", native.FunctionDoc{}, false
		}
		qualified, ok := a.fromImports[callee.Value]
		if !ok {
			return "", native.FunctionDoc{}, false
		}
		dot := strings.LastIndex(qualified, ".")
		module, name = qualified[:dot], qualified[dot+1:]
		if !native.IsNativeModule(module) {
			return "", native.FunctionDoc{}, false
		}
	default:
		return "", native.FunctionDoc{}, false
	}
	doc, ok := native.StdlibModuleDoc(module)
	if !ok {
		return "", native.FunctionDoc{}, false
	}
	fn, ok := doc.Functions[name]
	return module, fn, ok
}

// argumentType types a call argument, also by a call's declared result; a nullable result is checked by its base type, as a nullable variable is.
func (a *Analyzer) argumentType(expr ast.Expression) typeInfo {
	if t := a.expressionTypeName(expr); t.known {
		return t
	}
	result, ok := a.nativeResult(expr)
	if !ok {
		result, ok = a.callResultType(expr, true)
		ok = ok && a.nameableHere(result)
	}
	if !ok || isAnyType(result) || len(result.union) > 0 || len(result.intersection) > 0 {
		return typeInfo{}
	}
	if result.name != "null" {
		result.nullable = false
	}
	return result
}

// nativeResult types a native function or native class method call by its catalogued result.
func (a *Analyzer) nativeResult(expr ast.Expression) (typeInfo, bool) {
	call, ok := expr.(*ast.CallExpression)
	if !ok || len(call.TypeArguments) > 0 {
		return typeInfo{}, false
	}
	if result, ok := a.nativeCallResult(call); ok {
		return result, true
	}
	if selector, ok := call.Callee.(*ast.SelectorExpression); ok && selector.Name != nil && !selector.Optional {
		if _, isClass := a.methodReceiver(selector.Object); !isClass {
			return a.nativeMethodResult(call, selector)
		}
	}
	return typeInfo{}, false
}

// nativeMethodResult types a method call on a receiver statically known to be a native class.
func (a *Analyzer) nativeMethodResult(call *ast.CallExpression, selector *ast.SelectorExpression) (typeInfo, bool) {
	recv := a.receiverTypeName(selector.Object)
	if !recv.known || recv.nullable || len(recv.args) > 0 {
		return typeInfo{}, false
	}
	module, class, ok := native.SplitQualifiedClass(a.canonicalNativeType(recv.name))
	if !ok || !native.IsNativeModule(module) {
		return typeInfo{}, false
	}
	fn, ok := native.LookupClassMethods(module + "." + class)[selector.Name.Value]
	if !ok {
		return typeInfo{}, false
	}
	return a.catalogResult(module, fn, call)
}

// nativeResultName is the result of the overload a call selects, by argument count and then by argument types.
func (a *Analyzer) nativeResultName(fn native.FunctionDoc, call *ast.CallExpression) (string, bool) {
	plain := plainPositionalCall(call)
	if result, ok := fn.ResultForArity(len(call.Arguments), plain); ok || !plain {
		return result, ok
	}
	lists, results := append([][]string{fn.Params}, fn.Alternates...), fn.SignatureResults()
	if !slices.ContainsFunc(lists, takesNativeClass) || a.nativeClassUncertain(lists, call.Arguments) {
		return "", false
	}
	chosen := ""
	for i, params := range lists {
		if !native.ParamsAccept(params, len(call.Arguments)) {
			continue
		}
		if mismatch, mapped := a.nativeArgMismatch("", parseNativeParams(params), call.Arguments); !mapped || mismatch != "" {
			continue
		}
		if chosen != "" && results[i] != chosen {
			return "", false
		}
		chosen = results[i]
	}
	return chosen, chosen != ""
}

func takesNativeClass(params []string) bool {
	return slices.ContainsFunc(parseNativeParams(params), func(p nativeParam) bool { return namesNativeClass(p.typ) })
}

func (a *Analyzer) catalogResult(module string, fn native.FunctionDoc, call *ast.CallExpression) (typeInfo, bool) {
	result, ok := a.nativeResultName(fn, call)
	if !ok {
		return typeInfo{}, false
	}
	if result == "void" {
		return typeInfo{name: "null", nullable: true, known: true}, true
	}
	ref, err := parser.ParseTypeRef(result)
	if err != nil {
		return typeInfo{}, false
	}
	info := a.catalogTypeInfo(module, ref)
	return info, info.known
}

// catalogTypeInfo converts a catalogued type to what this file would call it; anything it cannot name exactly stays unknown.
func (a *Analyzer) catalogTypeInfo(module string, ref *ast.TypeRef) typeInfo {
	if ref.Operator != "" || ref.Signature || ref.ListAlias {
		return typeInfo{}
	}
	switch ref.Name {
	case "int", "float", "decimal", "string", "bool", "bytes":
		if len(ref.Arguments) > 0 {
			return typeInfo{}
		}
		return typeInfo{name: ref.Name, nullable: ref.Nullable, known: true}
	case "list", "set", "dict":
		want := 1
		if ref.Name == "dict" {
			want = 2
		}
		if len(ref.Arguments) != want {
			return typeInfo{}
		}
		args := make([]typeInfo, want)
		for i, arg := range ref.Arguments {
			args[i] = a.catalogTypeInfo(module, arg)
		}
		return typeInfo{name: ref.Name, nullable: ref.Nullable, known: true, args: args}
	}
	if len(ref.Arguments) > 0 {
		return typeInfo{}
	}
	owner, class := module, ref.Name
	if m, c, ok := native.SplitQualifiedClass(ref.Name); ok {
		owner, class = m, c
	}
	doc, ok := native.StdlibModuleDoc(owner)
	if !ok || !native.IsNativeModule(owner) || doc.Classes[class] == "" {
		return typeInfo{}
	}
	chosen := ""
	for alias, path := range a.aliasModules {
		if path != owner || !a.moduleAliases[alias] || (chosen != "" && alias > chosen) {
			continue
		}
		if _, shadowed := a.lookup(alias); !shadowed {
			chosen = alias
		}
	}
	if chosen == "" {
		return typeInfo{}
	}
	return typeInfo{name: chosen + "." + class, nullable: ref.Nullable, known: true}
}

// nativeClassKind reports whether name, spelled through an import alias, is a catalogued native class.
func (a *Analyzer) nativeClassKind(name string) bool {
	module, class, ok := native.SplitQualifiedClass(a.canonicalNativeType(name))
	if !ok || !native.IsNativeModule(module) {
		return false
	}
	doc, ok := native.StdlibModuleDoc(module)
	return ok && doc.Classes[class] != ""
}
