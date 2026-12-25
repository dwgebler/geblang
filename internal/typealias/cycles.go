package typealias

import (
	"slices"
	"strings"

	"geblang/internal/ast"
)

// Cycle is an alias whose target leads back to itself, so it has no finite expansion.
type Cycle struct {
	Alias *ast.TypeAliasStatement
}

func (c Cycle) Error() string {
	return "type alias " + c.Alias.Name.Value + " refers to itself; use a class for nested data, or any"
}

// Cycles lists the self-referring aliases stmts declares, in source order.
func Cycles(stmts []ast.Statement) []Cycle {
	targets := map[string]*ast.TypeAliasStatement{}
	var declared []*ast.TypeAliasStatement
	for _, stmt := range stmts {
		if alias, ok := Declared(stmt); ok {
			declared = append(declared, alias)
			targets[strings.ToLower(alias.Name.Value)] = alias
		}
	}
	var cycles []Cycle
	for _, alias := range declared {
		if reaches(alias, alias, targets, map[*ast.TypeAliasStatement]bool{}) {
			cycles = append(cycles, Cycle{Alias: alias})
		}
	}
	return cycles
}

func reaches(from, wanted *ast.TypeAliasStatement, targets map[string]*ast.TypeAliasStatement, seen map[*ast.TypeAliasStatement]bool) bool {
	seen[from] = true
	var next []*ast.TypeAliasStatement
	// An alias for a declaration that differs only by letter case is not a cycle.
	renames := from.Type.Name != from.Name.Value && strings.EqualFold(from.Type.Name, from.Name.Value)
	ast.Walk(from.Type, func(node any) bool {
		if ref, ok := node.(*ast.TypeRef); ok && ref != nil {
			if target := targets[strings.ToLower(ref.Name)]; target != nil && !(renames && ref == from.Type) {
				next = append(next, target)
			}
		}
		return true
	})
	return slices.ContainsFunc(next, func(target *ast.TypeAliasStatement) bool {
		return target == wanted || (!seen[target] && reaches(target, wanted, targets, seen))
	})
}
