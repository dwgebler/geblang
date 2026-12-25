package semantic

import "geblang/internal/ast"

// alwaysConstructs reports whether fn, undecorated and neither async nor a generator, returns only direct constructor calls of the program's own top-level class it declares to return.
func alwaysConstructs(program *ast.Program, fn *ast.FunctionStatement) bool {
	if fn.ReturnType == nil || fn.Body == nil || len(fn.Decorators) > 0 || len(fn.Generics) > 0 || fn.Async || ast.BlockContainsYield(fn.Body) {
		return false
	}
	class := fn.ReturnType.Name
	if !solelyNamesClass(program, class) {
		return false
	}
	returns, constructed, mentions := 0, 0, 0
	ast.Inspect(fn, func(node any) {
		switch n := node.(type) {
		case *ast.ReturnStatement:
			returns++
			if call, ok := n.Value.(*ast.CallExpression); ok {
				if ident, ok := call.Callee.(*ast.Identifier); ok && ident.Value == class {
					constructed++
				}
			}
		case *ast.Identifier:
			if n.Value == class {
				mentions++
			}
		case *ast.SelectCase:
			if n.Binding == class {
				mentions++
			}
		}
	})
	// Any further mention may be a binding that hides the class.
	return returns > 0 && constructed == returns && mentions == returns
}

// solelyNamesClass reports whether one class declaration is the only top-level binding of name.
func solelyNamesClass(program *ast.Program, name string) bool {
	classes := 0
	others := make([]ast.Statement, 0, len(program.Statements))
	for _, stmt := range program.Statements {
		if class := classStatement(stmt); class != nil && class.Name != nil && class.Name.Value == name {
			classes++
			continue
		}
		others = append(others, stmt)
	}
	return classes == 1 && !topLevelNames(others)[name]
}
