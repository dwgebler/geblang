package bytecode

import "geblang/internal/ast"

// FreeVariables names the identifiers a function reads from enclosing scopes, as closure capture sees them; all reports a computed reflect lookup that may read any of them.
func FreeVariables(params []ast.Parameter, body *ast.BlockStatement) (map[string]bool, bool) {
	scanner := newFreeVarSet(params)
	scanner.scanFunction(params, body)
	all := scanner.free[reflectAllLocals]
	delete(scanner.free, reflectAllLocals)
	return scanner.free, all
}
