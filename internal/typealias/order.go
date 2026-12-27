package typealias

import (
	"strings"

	"geblang/internal/ast"
)

// Declared returns the alias stmt declares, exported or not.
func Declared(stmt ast.Statement) (*ast.TypeAliasStatement, bool) {
	if export, ok := stmt.(*ast.ExportStatement); ok {
		stmt = export.Statement
	}
	alias, ok := stmt.(*ast.TypeAliasStatement)
	return alias, ok && alias.Name != nil && alias.Type != nil
}

// InOrder lists the type aliases stmts declares, each after the aliases its target names, so that resolving them one by one never meets an undeclared one.
func InOrder(stmts []ast.Statement) []*ast.TypeAliasStatement {
	pending := map[string]*ast.TypeAliasStatement{}
	var declared []*ast.TypeAliasStatement
	for _, stmt := range stmts {
		if alias, ok := Declared(stmt); ok && !alias.ExportOnly {
			declared = append(declared, alias)
			pending[strings.ToLower(alias.Name.Value)] = alias
		}
	}
	ordered := make([]*ast.TypeAliasStatement, 0, len(declared))
	var place func(name string)
	place = func(name string) {
		alias, waiting := pending[strings.ToLower(name)]
		if !waiting {
			return
		}
		delete(pending, strings.ToLower(name))
		ast.Walk(alias.Type, func(node any) bool {
			if ref, ok := node.(*ast.TypeRef); ok && ref != nil {
				place(ref.Name)
			}
			return true
		})
		ordered = append(ordered, alias)
	}
	for _, alias := range declared {
		place(alias.Name.Value)
	}
	return ordered
}
