package semantic

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
)

type nativeParam struct {
	name       string
	typ        string
	hasDefault bool
	variadic   bool
}

func parseNativeParams(raw []string) []nativeParam {
	params := make([]nativeParam, 0, len(raw))
	for _, p := range raw {
		parts := strings.SplitN(p, "=", 2)
		fields := strings.Fields(parts[0])
		if len(fields) == 0 {
			continue
		}
		param := nativeParam{name: fields[len(fields)-1], hasDefault: len(parts) == 2}
		if len(fields) > 1 {
			param.typ = strings.Join(fields[:len(fields)-1], " ")
		}
		if strings.HasPrefix(param.name, "...") || strings.HasPrefix(param.typ, "...") {
			param.variadic = true
			param.name = strings.TrimPrefix(param.name, "...")
			param.typ = strings.TrimPrefix(param.typ, "...")
		}
		params = append(params, param)
	}
	return params
}

// checkNativeCallArgTypes rejects a native module call whose statically typed arguments fit none of the catalog's parameter lists.
func (a *Analyzer) checkNativeCallArgTypes(call *ast.CallExpression) {
	selector, ok := call.Callee.(*ast.SelectorExpression)
	if !ok || selector.Name == nil {
		return
	}
	ident, ok := selector.Object.(*ast.Identifier)
	if !ok || !a.moduleAliases[ident.Value] {
		return
	}
	if _, shadowed := a.lookup(ident.Value); shadowed {
		return
	}
	for _, arg := range call.Arguments {
		if arg.Hole || arg.Spread {
			return
		}
	}
	module, name := a.aliasModules[ident.Value], selector.Name.Value
	if !native.ArityCheckedAtCompile(module, name) || native.ForwardsNamedArgs(module, name) {
		return
	}
	lists, ok := native.NativeParamLists(module, name)
	if !ok {
		return
	}
	first := ""
	for _, raw := range lists {
		mismatch, mapped := a.nativeArgMismatch(ident.Value+"."+name, parseNativeParams(raw), call.Arguments)
		if !mapped {
			continue
		}
		if mismatch == "" {
			return
		}
		if first == "" {
			first = mismatch
		}
	}
	if first != "" {
		a.errorAt(selector.Name.Token, "%s", first)
	}
}

// nativeArgMismatch describes the first argument that cannot match params; mapped is false when the arguments do not bind to this list.
func (a *Analyzer) nativeArgMismatch(callee string, params []nativeParam, args []ast.CallArgument) (string, bool) {
	required := 0
	for _, p := range params {
		if !p.hasDefault && !p.variadic {
			required++
		}
	}
	position := 0
	for _, arg := range args {
		var param nativeParam
		found := false
		switch {
		case arg.Name != nil:
			for _, p := range params {
				if strings.EqualFold(p.name, arg.Name.Value) {
					param, found = p, true
					break
				}
			}
		case position < len(params):
			param, found = params[position], true
			if !param.variadic {
				position++
			}
		}
		if !found {
			return "", false
		}
		actual := a.argumentType(arg.Value)
		if !actual.known || param.typ == "" || a.nativeArgAccepts(param, actual, len(args) >= required) {
			continue
		}
		return callee + " expects " + param.typ + " for parameter '" + param.name + "', got " + actual.display(), true
	}
	return "", true
}

func (a *Analyzer) nativeArgAccepts(param nativeParam, actual typeInfo, complete bool) bool {
	got := strings.ToLower(baseTypeName(actual.name))
	if got == "any" || got == "" || nativeTypeIsOpen(param.typ) || a.typeParamScope[baseTypeName(actual.name)] > 0 {
		return true
	}
	if got == "null" {
		return param.hasDefault || strings.Contains(param.typ, "?") || strings.Contains(param.typ, "null")
	}
	branches := strings.Split(param.typ, "|")
	takesHandle := false
	for _, branch := range branches {
		if _, ok := native.HandleKindNamed(nativeBranchName(branch)); ok {
			takesHandle = true
		}
	}
	for _, branch := range branches {
		// A call too short for this form is not judged by its class parameters.
		if !complete && !takesHandle && namesNativeClass(branch) {
			return true
		}
		if nativeTypeAccepts(a, strings.TrimSpace(branch), got, actual, takesHandle) {
			return true
		}
	}
	return false
}

func nativeBranchName(branch string) string {
	return baseTypeName(strings.TrimPrefix(strings.TrimSpace(branch), "?"))
}

var nativePrimitiveNames = map[string]bool{
	"int": true, "float": true, "decimal": true, "string": true, "bool": true, "bytes": true, "list": true, "dict": true, "set": true,
}

// nativeTypeAccepts is strict for a parameter that takes a resource handle: data cannot stand in for one.
func nativeTypeAccepts(a *Analyzer, target, got string, actual typeInfo, takesHandle bool) bool {
	want := strings.ToLower(nativeBranchName(target))
	numeric := got == "int" || got == "float" || got == "decimal"
	switch want {
	case "number", "float", "decimal":
		return numeric
	case "int", "string", "bool", "bytes", "list", "dict", "set":
		return got == want
	case "func", "callable":
		return a.isAssignableType("func", actual.name)
	}
	if !takesHandle {
		fits, _ := a.fitsNativeClass(target, actual)
		return fits
	}
	if nativePrimitiveNames[got] {
		return false
	}
	passed := baseTypeName(actual.name)
	if dot := strings.LastIndexByte(passed, '.'); dot >= 0 {
		passed = passed[dot+1:]
	}
	if _, isHandle := native.HandleKindNamed(passed); isHandle {
		kind, wantsHandle := native.HandleKindNamed(nativeBranchName(target))
		return wantsHandle && kind.Name == passed
	}
	return true
}

// fitsNativeClass reports whether actual can go where target, a catalogued class, is wanted; certain is false when that depends on the value.
func (a *Analyzer) fitsNativeClass(target string, actual typeInfo) (fits, certain bool) {
	if actual.known && actual.name == "null" {
		return strings.Contains(target, "?"), true
	}
	if !namesNativeClass(target) || !actual.known || actual.nullable || isAnyType(actual) || len(actual.union) > 0 || len(actual.intersection) > 0 || a.typeParamScope[actual.name] > 0 {
		return true, false
	}
	if nativePrimitiveNames[strings.ToLower(baseTypeName(actual.name))] {
		return false, true
	}
	name := nativeBranchName(target)
	if a.sourceTypes != nil {
		spelling := actual.name
		if actual.written != "" {
			spelling = actual.written
		}
		if root, ok := a.sourceTypes.nativeRoot(spelling); ok {
			return root == name, true
		}
		if a.sourceTypes.sourceRootedClass(spelling) {
			return false, true
		}
	}
	if a.canonicalNativeType(actual.name) == name {
		return true, true
	}
	want := a.catalogTypeInfo("", &ast.TypeRef{Name: name})
	if !want.known {
		return true, false
	}
	if a.resultMisfits(want, actual) {
		return false, true
	}
	return true, a.isAssignableType(want.name, actual.name)
}

// nativeClassUncertain reports an argument that a class parameter may or may not accept at run time.
func (a *Analyzer) nativeClassUncertain(lists [][]string, args []ast.CallArgument) bool {
	for _, raw := range lists {
		for i, param := range parseNativeParams(raw) {
			if i >= len(args) || !namesNativeClass(param.typ) {
				continue
			}
			actual := a.expressionTypeName(args[i].Value)
			if !actual.known {
				actual = a.argumentType(args[i].Value)
			}
			if _, certain := a.fitsNativeClass(param.typ, actual); !certain {
				return true
			}
		}
	}
	return false
}

// namesNativeClass reports a catalogued type written as module.Class.
func namesNativeClass(target string) bool {
	module, class, ok := native.SplitQualifiedClass(nativeBranchName(target))
	return ok && native.IsNativeType(module, class)
}

func nativeTypeIsOpen(typ string) bool {
	for _, branch := range strings.Split(typ, "|") {
		if strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(branch), "?")), "any") {
			return true
		}
	}
	return false
}

func baseTypeName(name string) string {
	if i := strings.Index(name, "<"); i >= 0 {
		return name[:i]
	}
	return name
}
