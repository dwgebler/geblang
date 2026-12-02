package check

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/semantic"
	"geblang/internal/typealias"
)

// moduleFunctionResolver returns the analyzer hook that supplies the signatures of functions and constructors declared in the file's imported source modules: by module alias for `alias.name(...)`, or by local name for `from m import name`. Native modules are left to the native catalog checks.
func moduleFunctionResolver(program *ast.Program, opts Options, cache *ModuleCache) func(string, string) ([]semantic.MethodSignature, bool) {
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
		canonical, member := "", name
		if qualifier != "" {
			alias, ok := aliases[qualifier]
			if !ok {
				return nil, false
			}
			canonical = alias.canonical
		} else {
			f, ok := froms[name]
			if !ok {
				return nil, false
			}
			canonical, member = f.canonical, f.member
		}
		if canonical == "" || IsNativeImport(canonical) || opts.Resolver == nil {
			return nil, false
		}
		path, err := opts.Resolver.Resolve(canonical)
		if err != nil {
			return nil, false
		}
		prog, _, err := cache.load(path)
		if err != nil {
			return nil, false
		}
		sigs, ok := semantic.ModuleCallSignatures(prog, member)
		canonicalize := typealias.Canonicalizer(prog, canonical)
		for i := range sigs {
			sigs[i].Params = canonicalParams(sigs[i].Params, canonicalize)
			sigs[i].Return = portableModuleReturn(prog, qualifier, sigs[i].Return, func(class string) bool {
				return froms[class] == fromName{canonical: canonical, member: class}
			})
		}
		return sigs, ok
	}
}

// portableModuleReturn rewrites a return type declared in another module as the checked file reads it, or nil when it cannot.
func portableModuleReturn(prog *ast.Program, qualifier string, ref *ast.TypeRef, imported func(string) bool) *ast.TypeRef {
	if ref == nil || ref.Left != nil || ref.Right != nil {
		return nil
	}
	if semantic.IsAmbientTypeName(ref.Name) {
		for _, arg := range ref.Arguments {
			if !semantic.IsAmbientTypeName(arg.Name) || len(arg.Arguments) > 0 || arg.Left != nil {
				return nil
			}
		}
		return ref
	}
	if len(ref.Arguments) > 0 || strings.Contains(ref.Name, ".") {
		return nil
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

// canonicalParams expands the declaring module's type aliases so an alias of built-in types is checked like its target.
func canonicalParams(params []*ast.TypeRef, canonicalize func(*ast.TypeRef) *ast.TypeRef) []*ast.TypeRef {
	out := make([]*ast.TypeRef, len(params))
	for i, p := range params {
		if p != nil {
			p = canonicalize(p)
		}
		out[i] = p
	}
	return out
}
