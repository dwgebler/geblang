package semantic

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/typealias"
)

// collectTypeAliases resolves every alias the file declares before any declaration is read, so one declared later or through another alias means the same everywhere.
func (a *Analyzer) collectTypeAliases(stmts []ast.Statement) {
	for _, alias := range typealias.InOrder(stmts) {
		key := strings.ToLower(alias.Name.Value)
		a.aliasRefs[key] = alias
		a.aliases[key] = a.typeInfoFromRef(alias.Type)
	}
}

// rejectAliasCycles reports aliases whose target leads back to themselves.
func (a *Analyzer) rejectAliasCycles(stmts []ast.Statement) {
	for _, cycle := range typealias.Cycles(stmts) {
		a.errorAt(cycle.Alias.Name.Token, "%s", cycle.Error())
	}
}

// supertype is the declaration an extends or implements clause names, with its type arguments, seen through this file's aliases.
func (a *Analyzer) supertype(ref *ast.TypeRef) (string, []*ast.TypeRef) {
	name, args := ref.Name, ref.Arguments
	for range a.aliasRefs {
		alias, ok := a.aliasRefs[strings.ToLower(name)]
		if !ok || alias.Name.Value != name {
			break
		}
		target, ok := aliasedName(alias, name)
		if !ok {
			return ref.Name, ref.Arguments
		}
		if name = target; len(alias.Type.Arguments) > 0 {
			args = alias.Type.Arguments
		}
	}
	return name, args
}

// expandAliases replaces the aliases ref names, this file's and imported ones, by their targets.
func (a *Analyzer) expandAliases(ref *ast.TypeRef) *ast.TypeRef {
	return typealias.Expand(ref, func(name string) (string, bool) {
		if alias, ok := a.aliasRefs[strings.ToLower(name)]; ok && alias.Name.Value == name {
			return alias.Type.String(), true
		}
		if a.typeAliasLookup == nil {
			return "", false
		}
		return a.typeAliasLookup(name)
	})
}

// namedHere reports that every type ref names is built in or declared in this file, so two of them differ exactly when their names do.
func (a *Analyzer) namedHere(ref *ast.TypeRef) bool {
	here := true
	ast.Walk(a.expandAliases(ref), func(node any) bool {
		if part, ok := node.(*ast.TypeRef); ok && part != nil && part.Operator == "" && !part.Signature {
			_, class := a.classes[part.Name]
			_, iface := a.interfaces[part.Name]
			_, enum := a.enums[part.Name]
			here = here && (ast.IsBuiltinTypeName(part.Name) || class || iface || enum || a.typeParamScope[part.Name] > 0)
		}
		return true
	})
	return here
}
