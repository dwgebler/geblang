package semantic

import (
	"strings"

	"geblang/internal/ast"
)

// alwaysConstructs reports whether fn, undecorated and neither async nor a generator, returns only direct constructor calls of the class it declares to return, named by its one top-level declaration or import.
func alwaysConstructs(program *ast.Program, fn *ast.FunctionStatement) bool {
	if fn.ReturnType == nil || fn.Body == nil || len(fn.Decorators) > 0 || len(fn.Generics) > 0 || fn.Async || ast.BlockContainsYield(fn.Body) {
		return false
	}
	root, member, qualified := strings.Cut(fn.ReturnType.Name, ".")
	if !solelyBound(program, root, qualified) {
		return false
	}
	names := func(callee ast.Expression) bool {
		if !qualified {
			ident, ok := callee.(*ast.Identifier)
			return ok && ident.Value == root
		}
		selector, ok := callee.(*ast.SelectorExpression)
		return ok && !selector.Optional && isIdentifier(selector.Object, root) && selector.Name != nil && selector.Name.Value == member
	}
	returns, constructed, mentions, uses := 0, 0, 0, 0
	ast.Inspect(fn, func(node any) {
		switch n := node.(type) {
		case *ast.ReturnStatement:
			returns++
			if call, ok := n.Value.(*ast.CallExpression); ok && names(call.Callee) {
				constructed++
				if !qualified {
					uses++
				}
			}
		case *ast.SelectorExpression:
			if qualified && isIdentifier(n.Object, root) {
				uses++
			}
		case *ast.Identifier:
			if n.Value == root {
				mentions++
			}
		case *ast.ImportStatement:
			if n.ModuleName() == root {
				mentions++
			}
		case *ast.SelectCase:
			if n.Binding == root {
				mentions++
			}
		}
	})
	// Any further mention may be a binding that hides the class or its module.
	return returns > 0 && constructed == returns && mentions == uses
}

func isIdentifier(expr ast.Expression, name string) bool {
	ident, ok := expr.(*ast.Identifier)
	return ok && ident.Value == name
}

// solelyBound reports whether name's only top-level binding is a class declaration or from-import, or, for a module, its import.
func solelyBound(program *ast.Program, name string, module bool) bool {
	bindings := 0
	others := make([]ast.Statement, 0, len(program.Statements))
	for _, stmt := range program.Statements {
		bound := 0
		if imp, ok := stmt.(*ast.ImportStatement); ok && module && imp.ModuleName() == name {
			bound++
		} else if from, ok := stmt.(*ast.FromImportStatement); ok && !module {
			for _, imported := range from.Names {
				if imported.Local() == name {
					bound++
				}
			}
		} else if class := classStatement(stmt); class != nil && !module && class.Name != nil && class.Name.Value == name {
			bound++
		}
		if bound == 0 {
			others = append(others, stmt)
		}
		bindings += bound
	}
	return bindings == 1 && !topLevelNames(others)[name]
}
