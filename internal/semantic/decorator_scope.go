package semantic

import (
	"strings"

	"geblang/internal/ast"
)

// decoratorScope lists the top-level names a decorator can resolve to; a decorator naming anything else is metadata the runtime never calls.
func decoratorScope(stmts []ast.Statement) map[string]bool {
	names := map[string]bool{}
	for name := range topLevelNames(stmts) {
		names[strings.ToLower(name)] = true
	}
	return names
}

// topLevelNames lists the values the top-level statements bind, as written.
func topLevelNames(stmts []ast.Statement) map[string]bool {
	names := map[string]bool{}
	add := func(ident *ast.Identifier) {
		if ident != nil {
			names[ident.Value] = true
		}
	}
	for _, stmt := range stmts {
		switch s := unwrapExport(stmt).(type) {
		case *ast.FunctionStatement:
			add(s.Name)
		case *ast.ClassStatement:
			add(s.Name)
		case *ast.DeclarationStatement:
			add(s.Name)
		case *ast.DestructuringStatement:
			for _, name := range s.Names {
				add(name)
			}
		case *ast.ImportStatement:
			names[s.ModuleName()] = true
		case *ast.FromImportStatement:
			for _, name := range s.Names {
				names[name.Local()] = true
			}
		}
	}
	return names
}

// wrapsResult reports whether any decorator may run and replace the decorated function.
func wrapsResult(decorators []ast.Decorator, scope map[string]bool) bool {
	for _, d := range decorators {
		if d.Name == nil {
			return true
		}
		name := strings.ToLower(d.Name.Value)
		if dot := strings.IndexByte(name, '.'); dot >= 0 {
			name = name[:dot]
		}
		if scope[name] {
			return true
		}
	}
	return false
}
