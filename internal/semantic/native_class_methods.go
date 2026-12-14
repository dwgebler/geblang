package semantic

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
)

// nativeModuleOf returns the native module an unshadowed import alias names.
func (a *Analyzer) nativeModuleOf(alias string) (string, bool) {
	if !a.moduleAliases[alias] {
		return "", false
	}
	if _, shadowed := a.lookup(alias); shadowed {
		return "", false
	}
	module := a.aliasModules[alias]
	return module, native.IsNativeModule(module)
}

// nativeClassResult types `mod.fn(...)` as `mod.Class` when fn returns a native class whose methods are exactly catalogued.
func (a *Analyzer) nativeClassResult(call *ast.CallExpression, selector *ast.SelectorExpression) typeInfo {
	ident, ok := selector.Object.(*ast.Identifier)
	if !ok {
		return typeInfo{}
	}
	module, ok := a.nativeModuleOf(ident.Value)
	if !ok {
		return typeInfo{}
	}
	doc, ok := native.StdlibModuleDoc(module)
	if !ok {
		return typeInfo{}
	}
	fn, ok := doc.Functions[selector.Name.Value]
	if !ok {
		return typeInfo{}
	}
	class := strings.TrimPrefix(strings.TrimSpace(fn.Result), module+".")
	if _, isHandle := native.HandleKindNamed(class); isHandle && doc.Classes[class] != "" {
		return typeInfo{name: ident.Value + "." + class, known: true}
	}
	if len(fn.Alternates) > 0 && !onlyPrimaryCall(fn, call) {
		return typeInfo{}
	}
	if _, exact := native.ExactClassMethods(module, class); !exact {
		return typeInfo{}
	}
	return typeInfo{name: ident.Value + "." + class, known: true}
}

// nativeClassMembers returns the method surface of an exactly catalogued native class named through its module alias.
func (a *Analyzer) nativeClassMembers(name string) (map[string]bool, bool) {
	alias, class, ok := strings.Cut(name, ".")
	if !ok {
		return nil, false
	}
	module, ok := a.nativeModuleOf(alias)
	if !ok {
		return nil, false
	}
	methods, ok := native.ExactClassMethods(module, class)
	if !ok {
		return nil, false
	}
	members := make(map[string]bool, len(methods))
	for method := range methods {
		members[strings.ToLower(method)] = true
	}
	return members, true
}

// canonicalNativeType spells a catalogued native class named through an import alias with its module name, so p.Result and process.Result compare equal.
func (a *Analyzer) canonicalNativeType(name string) string {
	alias, class, ok := strings.Cut(name, ".")
	if !ok {
		return name
	}
	module, isNative := a.nativeModuleOf(alias)
	if !isNative {
		return name
	}
	if doc, ok := native.StdlibModuleDoc(module); !ok || doc.Classes[class] == "" {
		return name
	}
	return module + "." + class
}

// onlyPrimaryCall reports whether a call's plain positional arguments can bind only to fn's primary signature, whose Result is the one catalogued.
func onlyPrimaryCall(fn native.FunctionDoc, call *ast.CallExpression) bool {
	for _, arg := range call.Arguments {
		if arg.Name != nil || arg.Spread || arg.Hole {
			return false
		}
	}
	return fn.OnlyPrimaryAccepts(len(call.Arguments))
}
