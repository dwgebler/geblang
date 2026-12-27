package check

import (
	"fmt"
	"strings"

	"geblang/internal/ast"
)

// MissingLazyImports reports imports inside bodies that name no module, except in a try block, where a program may handle that.
func MissingLazyImports(file string, program *ast.Program, opts Options) []Diagnostic {
	if opts.Resolver == nil || program == nil {
		return nil
	}
	skip := map[any]bool{}
	for _, stmt := range program.Statements {
		skip[stmt] = true
	}
	diags := []Diagnostic{}
	ast.Inspect(program, func(node any) {
		if try, ok := node.(*ast.TryStatement); ok && len(try.Catches) > 0 {
			ast.Inspect(try.Body, func(inner any) { skip[inner] = true })
		}
		if stmt, ok := node.(ast.Statement); ok && !skip[node] {
			if d, missing := missingImport(file, stmt, opts); missing {
				diags = append(diags, d)
			}
		}
	})
	return withoutRepeatedDiagnostics(diags)
}

func missingImport(file string, stmt ast.Statement, opts Options) (Diagnostic, bool) {
	path, tok := importPath(stmt)
	canonical := strings.Join(path, ".")
	if canonical == "" || IsNativeImport(canonical) {
		return Diagnostic{}, false
	}
	// Engine-native modules such as secureRandom are not all in NativeModuleNames.
	if _, native := opts.NativeSymbols[canonical]; native {
		return Diagnostic{}, false
	}
	if _, err := opts.Resolver.Resolve(canonical); err != nil {
		return Diagnostic{
			File: file, Line: tok.Line, Column: tok.Column, Severity: SeverityError, Rule: "import",
			Message: fmt.Sprintf("cannot resolve import %s: %v", canonical, err),
		}, true
	}
	return Diagnostic{}, false
}
