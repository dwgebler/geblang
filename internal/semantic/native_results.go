package semantic

import (
	"maps"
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
	if t := a.nativeConstruction(expr); t.known {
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

// nativeConstruction types `Class(...)` for a built-in class, by the spelling used here.
func (a *Analyzer) nativeConstruction(expr ast.Expression) typeInfo {
	call, ok := expr.(*ast.CallExpression)
	if !ok || a.sourceTypes == nil {
		return typeInfo{}
	}
	name := ""
	switch callee := call.Callee.(type) {
	case *ast.SelectorExpression:
		ident, ok := callee.Object.(*ast.Identifier)
		if !ok || callee.Name == nil || callee.Optional {
			return typeInfo{}
		}
		if _, isNative := a.nativeModuleOf(ident.Value); !isNative {
			return typeInfo{}
		}
		name = a.memberTypeName(ident.Value, callee.Name.Value)
	case *ast.Identifier:
		if _, shadowed := a.lookup(callee.Value); shadowed {
			return typeInfo{}
		}
		name = callee.Value
	default:
		return typeInfo{}
	}
	if _, declared := a.sourceTypes.decl(a.sourceTypes.root, name); declared {
		return typeInfo{}
	}
	if _, ok := a.sourceTypes.nativeRoot(name); !ok {
		return typeInfo{}
	}
	return typeInfo{name: name, known: true}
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
	return a.nativeClassMethodResult(a.receiverTypeName(selector.Object), call, selector.Name.Value)
}

func (a *Analyzer) nativeClassMethodResult(recv typeInfo, call *ast.CallExpression, method string) (typeInfo, bool) {
	if !recv.known || recv.nullable || len(recv.args) > 0 {
		return typeInfo{}, false
	}
	module, class, ok := native.SplitQualifiedClass(a.canonicalNativeType(recv.name))
	if !ok || !native.IsNativeModule(module) {
		return typeInfo{}, false
	}
	fn, ok := native.LookupClassMethods(module + "." + class)[method]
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

// maxArgumentTypes bounds the argument type combinations tried for one call.
const maxArgumentTypes = 16

// nativeResultsByArgument lists the results a native call can have when an argument is a union or nullable, one per form a member selects; ok is false when a member's form is not certain.
func (a *Analyzer) nativeResultsByArgument(expr ast.Expression) ([]typeInfo, bool) {
	call, ok := expr.(*ast.CallExpression)
	if !ok || len(call.TypeArguments) > 0 || !plainPositionalCall(call) {
		return nil, false
	}
	_, fn, ok := a.nativeCallDoc(call)
	if !ok {
		return nil, false
	}
	lists := append([][]string{fn.Params}, fn.Alternates...)
	if !slices.ContainsFunc(lists, takesNativeClass) {
		return nil, false
	}
	combinations := []map[ast.Expression]typeInfo{{}}
	for _, arg := range call.Arguments {
		members := memberTypes(a.expressionTypeName(arg.Value))
		if declared, ok := a.declaredUnionResult(arg.Value); ok && len(members) < 2 {
			members = memberTypes(declared)
		}
		if len(members) < 2 {
			continue
		}
		if len(combinations)*len(members) > maxArgumentTypes {
			return nil, false
		}
		var next []map[ast.Expression]typeInfo
		for _, chosen := range combinations {
			for _, member := range members {
				types := maps.Clone(chosen)
				types[arg.Value] = member
				next = append(next, types)
			}
		}
		combinations = next
	}
	if len(combinations) < 2 {
		return nil, false
	}
	saved := a.branchTypes
	defer func() { a.branchTypes = saved }()
	var results []typeInfo
	for _, types := range combinations {
		a.branchTypes = maps.Clone(types)
		for expr, typ := range saved {
			if _, chosen := types[expr]; !chosen {
				a.branchTypes[expr] = typ
			}
		}
		if a.nativeClassUncertain(lists, call.Arguments) {
			return nil, false
		}
		if a.fitsNoNativeForm(lists, call.Arguments) {
			continue
		}
		result, ok := a.nativeCallResult(call)
		if !ok {
			return nil, false
		}
		if !slices.ContainsFunc(results, func(seen typeInfo) bool { return sameResult(seen, result) }) {
			results = append(results, result)
		}
	}
	return results, len(results) > 0
}

// memberTypes splits a union, and a nullable type into its base and null.
func memberTypes(t typeInfo) []typeInfo {
	var members []typeInfo
	null := false
	alternatives := t.union
	if len(alternatives) == 0 {
		alternatives = []typeInfo{t}
	}
	for _, member := range alternatives {
		null = null || member.nullable
		member.nullable, member.declaredNullable = false, false
		if member.name != "null" {
			members = append(members, member)
		}
	}
	if null {
		members = append(members, typeInfo{name: "null", known: true})
	}
	return members
}

func (a *Analyzer) fitsNoNativeForm(lists [][]string, args []ast.CallArgument) bool {
	for _, params := range lists {
		if mismatch, mapped := a.nativeArgMismatch("", parseNativeParams(params), args); mapped && mismatch == "" {
			return false
		}
	}
	return true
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
			if arg.Name == "any" {
				args[i].written = "any"
			}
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
	return typeInfo{name: a.memberTypeName(chosen, class), nullable: ref.Nullable, known: true}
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
