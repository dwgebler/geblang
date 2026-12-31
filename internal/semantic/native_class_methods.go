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

// memberTypeName spells member of the module alias imports as a type is written, so a member read as a value compares equal to an annotation.
func (a *Analyzer) memberTypeName(alias, member string) string {
	if qualifier, ok := a.typeQualifiers[alias]; ok {
		return qualifier + "." + member
	}
	return alias + "." + member
}

// nativeTypeModule returns the native module a type's qualifier names.
func (a *Analyzer) nativeTypeModule(qualifier string) (string, bool) {
	if a.typeQualifiers[qualifier] == qualifier {
		return a.nativeModuleOf(qualifier)
	}
	for alias, written := range a.typeQualifiers {
		if written == qualifier && a.aliasModules[alias] == qualifier {
			return qualifier, native.IsNativeModule(qualifier)
		}
	}
	return "", false
}

// nativeClassResult types `mod.fn(...)` as `mod.Class` when fn returns a native class listed as an inferred result.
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
	result, ok := a.nativeResultName(fn, call)
	if !ok {
		return typeInfo{}
	}
	class := strings.TrimPrefix(result, module+".")
	if _, isHandle := native.HandleKindNamed(class); isHandle && doc.Classes[class] != "" {
		return typeInfo{name: a.memberTypeName(ident.Value, class), known: true}
	}
	if !native.InferredResultClass(module, class) {
		return typeInfo{}
	}
	return typeInfo{name: a.memberTypeName(ident.Value, class), known: true}
}

// nativeClassNamed splits a type name written through a module alias or a from import into its native module and class.
func (a *Analyzer) nativeClassNamed(name string) (module, class string, ok bool) {
	if qualifier, class, qualified := cutQualifier(name); qualified {
		if module, ok = a.nativeTypeModule(qualifier); ok {
			return module, class, true
		}
		if !a.missingMethodReports {
			return "", "", false
		}
		// A from-imported type expands to its module's name, which the file need not import.
		return qualifier, class, !a.moduleAliases[qualifier] && isQualifiedNativeType(name)
	}
	if _, declared := a.classes[name]; declared || !a.missingMethodReports || a.typeParamScope[name] > 0 {
		return "", "", false
	}
	if bound, ok := a.lookup(name); ok && bound.imported {
		return cutQualifier(bound.importedNative)
	}
	return cutQualifier(a.fromImports[name])
}

// nativeClassMembers returns the method surface of an exactly catalogued native class named through its module alias or a from import.
func (a *Analyzer) nativeClassMembers(name string) (map[string]bool, bool) {
	module, class, ok := a.nativeClassNamed(name)
	if !ok || !a.missingMethodReports && !native.InferredResultClass(module, class) {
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
	for _, method := range native.ProtocolMethods(module, class) {
		members[method] = true
	}
	return members, true
}

// nativeMemberReceiver returns the written name of a native function or class used as a receiver; neither has static methods.
func (a *Analyzer) nativeMemberReceiver(expr ast.Expression) (string, bool) {
	if !a.missingMethodReports {
		return "", false
	}
	var module, member, written string
	switch expr := expr.(type) {
	case *ast.SelectorExpression:
		ident, ok := expr.Object.(*ast.Identifier)
		if !ok || expr.Name == nil || expr.Optional {
			return "", false
		}
		if module, ok = a.nativeModuleOf(ident.Value); !ok {
			return "", false
		}
		member, written = expr.Name.Value, expr.String()
	case *ast.Identifier:
		qualified := a.fromImports[expr.Value]
		if bound, ok := a.lookup(expr.Value); ok && bound.imported {
			qualified = bound.importedNative
		} else if _, imported := a.importedClassReceiver(expr); !imported {
			return "", false
		}
		var ok bool
		if module, member, ok = cutQualifier(qualified); !ok {
			return "", false
		}
		written = expr.Value
	}
	return written, native.IsCallableMember(module, member)
}

// canonicalNativeType spells a catalogued native class named through an import alias with its module name, so p.Result and process.Result compare equal.
func (a *Analyzer) canonicalNativeType(name string) string {
	if a.typeAliasLookup != nil {
		if target, ok := a.typeAliasLookup(name); ok && isQualifiedNativeType(target) {
			return target
		}
	}
	qualifier, class, ok := cutQualifier(name)
	if !ok {
		return name
	}
	module, isNative := a.nativeTypeModule(qualifier)
	if !isNative {
		return name
	}
	if native.IsNativeType(module, class) {
		return module + "." + class
	}
	if doc, ok := native.StdlibModuleDoc(module); !ok || doc.Classes[class] == "" {
		return name
	}
	return module + "." + class
}

func cutQualifier(name string) (qualifier, member string, ok bool) {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 {
		return "", "", false
	}
	return name[:dot], name[dot+1:], true
}

func (a *Analyzer) sameTypeName(left, right string) bool {
	return left == right || a.canonicalNativeType(left) == a.canonicalNativeType(right)
}

func isQualifiedNativeType(name string) bool {
	module, member, ok := strings.Cut(name, ".")
	return ok && native.IsNativeType(module, member)
}

// plainPositionalCall reports whether the argument count alone decides which overload a call binds to.
func plainPositionalCall(call *ast.CallExpression) bool {
	for _, arg := range call.Arguments {
		if arg.Name != nil || arg.Spread || arg.Hole {
			return false
		}
	}
	return true
}
