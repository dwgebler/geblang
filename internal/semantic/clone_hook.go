package semantic

import "geblang/internal/ast"

const cloneHookName = "__clone"

// validateCloneHooks checks each __clone declaration: an instance method returning void that takes nothing or the original object.
func (a *Analyzer) validateCloneHooks(stmts []ast.Statement) {
	for _, stmt := range stmts {
		if export, ok := stmt.(*ast.ExportStatement); ok {
			stmt = export.Statement
		}
		switch decl := stmt.(type) {
		case *ast.ClassStatement:
			var hooks []*ast.FunctionStatement
			for _, member := range decl.Members {
				if fn, ok := member.(*ast.FunctionStatement); ok && fn.Name != nil && fn.Name.Value == cloneHookName {
					hooks = append(hooks, fn)
				}
			}
			a.validateCloneHookSet(decl.Name.Value, hooks)
		case *ast.InterfaceStatement:
			var hooks []*ast.FunctionStatement
			for _, fn := range decl.Defaults {
				if fn.Name != nil && fn.Name.Value == cloneHookName {
					hooks = append(hooks, fn)
				}
			}
			for _, sig := range decl.Methods {
				if sig.Name != nil && sig.Name.Value == cloneHookName {
					hooks = append(hooks, &ast.FunctionStatement{Token: sig.Token, Name: sig.Name, Parameters: sig.Parameters, ReturnType: sig.ReturnType})
				}
			}
			a.validateCloneHookSet(decl.Name.Value, hooks)
		}
	}
}

func (a *Analyzer) validateCloneHookSet(owner string, hooks []*ast.FunctionStatement) {
	for i, fn := range hooks {
		label := owner + "." + cloneHookName
		if i > 0 {
			a.errorAt(fn.Token, "%s is declared more than once; declare either __clone() or __clone(%s original)", label, owner)
			continue
		}
		if fn.Static {
			a.errorAt(fn.Token, "%s must not be static", label)
		}
		if fn.ReturnType != nil && fn.ReturnType.Name != "void" {
			a.errorAt(fn.Token, "%s must declare return type void, got %q", label, fn.ReturnType.Name)
		}
		switch len(fn.Parameters) {
		case 0:
		case 1:
			param := fn.Parameters[0]
			if param.Variadic || param.Default != nil || param.Type == nil || param.Type.Name != owner || param.Type.Nullable {
				a.errorAt(fn.Token, "%s parameter must be the original object, declared as %s original", label, owner)
			}
		default:
			a.errorAt(fn.Token, "%s takes no parameters or the original object (%s original), got %d parameters", label, owner, len(fn.Parameters))
		}
	}
}
