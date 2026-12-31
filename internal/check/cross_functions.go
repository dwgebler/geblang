package check

import (
	"slices"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/semantic"
	"geblang/internal/typealias"
)

// moduleFunctionResolver returns the analyzer hook that supplies the signatures of functions and constructors declared in the file's imported source modules: by module alias for `alias.name(...)`, or by local name for `from m import name`. Native modules are left to the native catalog checks.
func moduleFunctionResolver(program *ast.Program, opts Options, cache *ModuleCache, graph *classGraph) func(string, string) ([]semantic.MethodSignature, bool) {
	aliases := collectImportAliases(program)
	type fromName struct{ canonical, member string }
	froms := map[string]fromName{}
	for _, stmt := range program.Statements {
		from, ok := stmt.(*ast.FromImportStatement)
		if !ok {
			continue
		}
		canonical := joinPath(from.Path)
		for _, item := range from.Names {
			if item.Name != nil && item.Local() != "" {
				froms[item.Local()] = fromName{canonical: canonical, member: item.Name.Value}
			}
		}
	}
	return func(qualifier, name string) ([]semantic.MethodSignature, bool) {
		canonical, member, types := "", name, ""
		if qualifier != "" {
			alias, ok := aliases[qualifier]
			if !ok {
				return nil, false
			}
			canonical, types = alias.canonical, alias.types
		} else {
			f, ok := froms[name]
			if !ok {
				return nil, false
			}
			canonical, member = f.canonical, f.member
		}
		if aliasModule, class, aliased := graph.aliasedClass(canonical, member); aliased {
			canonical, member = aliasModule, class
		}
		if canonical == "" || IsNativeImport(canonical) || opts.Resolver == nil {
			return nil, false
		}
		path, err := opts.Resolver.Chosen(canonical)
		if err != nil {
			return nil, false
		}
		prog, _, err := cache.load(path)
		if err != nil {
			return nil, false
		}
		sigs, ok := semantic.ModuleCallSignatures(prog, member)
		if !ok {
			sigs, ok = semantic.ConstructorlessSubclassSignatures(prog, canonical, member, sourceProgramLoader(opts, cache))
		}
		canonicalize := typealias.Canonicalizer(prog, canonical)
		scope := graph.module(canonical)
		for i := range sigs {
			sigs[i].Params = portableParams(graph, scope, sigs[i], canonicalize)
			sigs[i].Return = portableModuleReturn(prog, types, sigs[i].Return, func(class string) bool {
				return froms[class] == fromName{canonical: canonical, member: class}
			}, opts.Lint)
		}
		return sigs, ok
	}
}

func sourceProgramLoader(opts Options, cache *ModuleCache) func(string) (*ast.Program, bool) {
	return func(canonical string) (*ast.Program, bool) {
		path, err := opts.Resolver.Chosen(canonical)
		if err != nil {
			return nil, false
		}
		parsed, _, err := cache.load(path)
		return parsed, err == nil
	}
}

// portableModuleReturn rewrites a return type declared in another module as the checked file reads it, or nil when it cannot; elements also rewrites the module's classes inside a collection.
func portableModuleReturn(prog *ast.Program, qualifier string, ref *ast.TypeRef, imported func(string) bool, elements bool) *ast.TypeRef {
	if ref == nil || ref.Left != nil || ref.Right != nil || ref.Signature {
		return nil
	}
	ref = typealias.Expand(ref, native.ScopedTypeLookup(prog, "", noAliases))
	if namesSameTypeEverywhere(ref.Name) {
		out := *ref
		out.Arguments = slices.Clone(ref.Arguments)
		for i, arg := range ref.Arguments {
			if namesSameTypeEverywhere(arg.Name) && len(arg.Arguments) == 0 && arg.Left == nil {
				continue
			}
			if !elements {
				return nil
			}
			if out.Arguments[i] = portableModuleReturn(prog, qualifier, arg, imported, true); out.Arguments[i] == nil {
				return nil
			}
		}
		return &out
	}
	if len(ref.Arguments) > 0 {
		return nil
	}
	if alias, class, dotted := cutLastDot(ref.Name); dotted {
		return nativeClassReturn(prog, ref, alias, class)
	}
	if _, isClass := semantic.ExtractModel(prog).Classes[ref.Name]; !isClass {
		return nil
	}
	if qualifier == "" {
		if !imported(ref.Name) {
			return nil
		}
		return ref
	}
	return &ast.TypeRef{Token: ref.Token, Name: qualifier + "." + ref.Name, Nullable: ref.Nullable}
}

func noAliases(string) (string, bool) { return "", false }

// namesSameTypeEverywhere reports a name every module reads alike: a built-in type or a native type with its module.
func namesSameTypeEverywhere(name string) bool {
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		return native.IsNativeType(name[:dot], name[dot+1:])
	}
	return semantic.IsAmbientTypeName(name) && !native.IsAmbientNativeType(name)
}

// nativeClassReturn respells a native class from the other module's import alias to its canonical module.
func nativeClassReturn(prog *ast.Program, ref *ast.TypeRef, alias, class string) *ast.TypeRef {
	imp, ok := importAlias{}, false
	for _, candidate := range collectImportAliases(prog) {
		if candidate.types == alias {
			imp, ok = candidate, true
		}
	}
	if !ok || !imp.native {
		return nil
	}
	if doc, ok := native.StdlibModuleDoc(imp.canonical); !ok || doc.Classes[class] == "" {
		return nil
	}
	return &ast.TypeRef{Token: ref.Token, Name: imp.canonical + "." + class, Nullable: ref.Nullable}
}

// portableParams spells each parameter type as the checked file reads it; a type the file cannot name becomes untyped (nil).
func portableParams(graph *classGraph, scope *moduleScope, sig semantic.MethodSignature, canonicalize func(*ast.TypeRef) *ast.TypeRef) []*ast.TypeRef {
	out := make([]*ast.TypeRef, len(sig.Params))
	for i, p := range sig.Params {
		if p == nil {
			continue
		}
		if scope != nil {
			out[i] = graph.boundParamRef(scope, p, nil, sig.TypeParams, nil)
			continue
		}
		if expanded := canonicalize(p); builtinTypeRef(expanded) {
			out[i] = expanded
		}
	}
	return out
}

func builtinTypeRef(ref *ast.TypeRef) bool {
	if ref == nil {
		return true
	}
	if ref.Operator == "" && !ast.IsBuiltinTypeName(ref.Name) {
		return false
	}
	for _, arg := range ref.NestedTypes() {
		if !builtinTypeRef(arg) {
			return false
		}
	}
	return builtinTypeRef(ref.Left) && builtinTypeRef(ref.Right)
}
