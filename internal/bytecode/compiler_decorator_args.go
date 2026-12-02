package bytecode

import (
	"fmt"

	"geblang/internal/ast"
)

// checkDecoratorArguments rejects a non-literal decorator argument in every position, since some positions would otherwise drop it silently.
func checkDecoratorArguments(program *ast.Program) error {
	var first *locatedError
	ast.Inspect(program, func(node any) {
		decorator, ok := node.(*ast.Decorator)
		if !ok || decorator.Name == nil {
			return
		}
		for _, arg := range decorator.Arguments {
			var bad ast.Expression
			text := ""
			switch {
			case arg.Hole:
				text = "_"
			case arg.Spread:
				bad, text = arg.Value, "..."+arg.Value.String()
			default:
				if bad = ast.InvalidDecoratorArgument(arg.Value); bad == nil {
					continue
				}
				text = bad.String()
			}
			tok := ast.LeadingToken(bad)
			if tok.Line == 0 {
				tok = decorator.Token
			}
			if first == nil || tok.Line < first.line || (tok.Line == first.line && tok.Column < first.column) {
				first = &locatedError{line: tok.Line, column: tok.Column, err: fmt.Errorf("decorator @%s: unsupported decorator argument expression %s; arguments must be literals, literal collections, types or functions", decorator.Name.Value, text)}
			}
		}
	})
	if first != nil {
		return *first
	}
	return nil
}
