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
