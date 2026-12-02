// Package inheritance finds extends cycles among a module's class and interface declarations.
package inheritance

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/token"
)

// Cycle is an extends chain that returns to its first declaration.
type Cycle struct {
	Path  []string
	Decl  ast.Statement
	Token token.Token
}

func (c Cycle) Error() string {
	return "inheritance cycle: " + strings.Join(c.Path, " -> ")
}

type node struct {
	name  string
	decl  ast.Statement
	edges []*ast.TypeRef
}

// Find reports every extends cycle among the top-level declarations in stmts, resolving same-module type aliases; foldCase matches names case-insensitively as the VM does.
func Find(stmts []ast.Statement, foldCase bool) []Cycle {
	key := func(name string) string {
		if foldCase {
			return strings.ToLower(name)
		}
		return name
	}
	var nodes []*node
	byName := map[string]*node{}
	aliases := map[string]*ast.TypeRef{}
	for _, stmt := range stmts {
		if exported, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exported.Statement
		}
		var n *node
		switch s := stmt.(type) {
		case *ast.ClassStatement:
			if s.Name == nil {
				continue
			}
			n = &node{name: s.Name.Value, decl: s}
			if s.Extends != nil {
				n.edges = []*ast.TypeRef{s.Extends}
			}
		case *ast.InterfaceStatement:
			if s.Name == nil {
				continue
			}
			n = &node{name: s.Name.Value, decl: s, edges: s.Parents}
		case *ast.TypeAliasStatement:
			if s.Name != nil && s.Type != nil {
				aliases[key(s.Name.Value)] = s.Type
			}
			continue
		default:
			continue
		}
		nodes = append(nodes, n)
		if _, dup := byName[key(n.name)]; !dup {
			byName[key(n.name)] = n
		}
	}
	resolve := func(ref *ast.TypeRef) *node {
		seen := map[string]bool{}
		for ref != nil && ref.Operator == "" && !strings.Contains(ref.Name, ".") {
			k := key(ref.Name)
			if n, ok := byName[k]; ok {
				return n
			}
			if seen[k] {
				return nil
			}
			seen[k] = true
			ref = aliases[k]
		}
		return nil
	}
	const (
		unvisited = iota
		visiting
		done
	)
	state := map[*node]int{}
	var stack []*node
	var stackRefs []*ast.TypeRef
	var cycles []Cycle
	var visit func(n *node)
	visit = func(n *node) {
		state[n] = visiting
		stack = append(stack, n)
		for _, ref := range n.edges {
			next := resolve(ref)
			if next == nil {
				continue
			}
			stackRefs = append(stackRefs, ref)
			switch state[next] {
			case unvisited:
				visit(next)
			case visiting:
				start := len(stack) - 1
				for stack[start] != next {
					start--
				}
				path := make([]string, 0, len(stack)-start+1)
				for _, member := range stack[start:] {
					path = append(path, member.name)
				}
				path = append(path, next.name)
				cycles = append(cycles, Cycle{Path: path, Decl: next.decl, Token: stackRefs[start].Token})
			}
			stackRefs = stackRefs[:len(stackRefs)-1]
		}
		stack = stack[:len(stack)-1]
		state[n] = done
	}
	for _, n := range nodes {
		if state[n] == unvisited {
			visit(n)
		}
	}
	return cycles
}
