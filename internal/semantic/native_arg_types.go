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
		actual := a.expressionTypeName(arg.Value)
		if !actual.known || param.typ == "" || a.nativeArgAccepts(param, actual) {
			continue
		}
		return callee + " expects " + param.typ + " for parameter '" + param.name + "', got " + actual.display(), true
	}
	return "", true
}

func (a *Analyzer) nativeArgAccepts(param nativeParam, actual typeInfo) bool {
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
		return true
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
