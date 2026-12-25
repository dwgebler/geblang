package semantic

import "geblang/internal/ast"

// SourceClassRelations follows lexical imports without evaluating module code.
func SourceClassRelations(program *ast.Program, canonical string, load func(string) (*ast.Program, bool)) func(target, actual string) (assignable, known bool) {
	return NewSourceTypeGraph(program, canonical, load).classExtends
}
