package semantic

import (
	"geblang/internal/ast"
	"geblang/internal/runtime"
)

// ModuleExports returns the names a source module exposes to importers: its `export` declarations.
func ModuleExports(program *ast.Program) map[string]struct{} {
	exports := map[string]struct{}{}
	if program == nil {
		return exports
	}
	for _, stmt := range program.Statements {
		if s, ok := stmt.(*ast.ExportStatement); ok {
			if ds, ok := s.Statement.(*ast.DestructuringStatement); ok && ds.Define {
				for _, n := range ds.Names {
					exports[n.Value] = struct{}{}
				}
				continue
			}
			if name := exportedName(s.Statement); name != "" {
				exports[name] = struct{}{}
			}
		}
	}
	return exports
}

func exportedName(stmt ast.Statement) string {
	switch s := stmt.(type) {
	case *ast.FunctionStatement:
		if s.Name != nil {
			return s.Name.Value
		}
	case *ast.ClassStatement:
		if s.Name != nil {
			return s.Name.Value
		}
	case *ast.InterfaceStatement:
		if s.Name != nil {
			return s.Name.Value
		}
	case *ast.EnumStatement:
		if s.Name != nil {
			return s.Name.Value
		}
	case *ast.DeclarationStatement:
		if s.Name != nil {
			return s.Name.Value
		}
	case *ast.TypeAliasStatement:
		if s.Name != nil && s.Type != nil && s.Type.Operator == "" && len(s.Type.Arguments) == 0 && !runtime.IsBuiltinTypeName(s.Type.Name) {
			return s.Name.Value
		}
	}
	return ""
}
