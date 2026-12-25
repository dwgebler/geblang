package evaluator_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// programFiles run the evaluator's own program; every other file holds natives, which a VM may call.
var programFiles = map[string]bool{
	"evaluator.go":           true,
	"eval_classes.go":        true,
	"eval_clone_hooks.go":    true,
	"eval_method_patches.go": true,
	"eval_reflect.go":        true,
	"eval_testing.go":        true,
	"native_caller.go":       true,
	"primitive_dispatch.go":  true,
}

var programOnly = map[string]string{
	"ConversionContext":     "callerOf(call).conversion()",
	"displayString":         "callerOf(call).display(value)",
	"invokeInstanceMethod":  "callerOf(call).invoke(instance, name, args)",
	"applyFunctionWithThis": "callerOf(call).invoke(instance, name, args)",
	"applyFunction":         "callerOf(call).call(callback, args)",
	"callValue":             "callerOf(call).call(callback, args)",
	"vmDispatcher":          "callerOf(call)",
}

func TestNatives_ReachProgramObjectsOnlyThroughTheirCaller(t *testing.T) {
	// Arrange
	allowed := map[string]bool{
		"eval_collections.go collectionsLazyMap callValue":    true,
		"eval_collections.go collectionsLazyFilter callValue": true,
		"eval_db_row_mapper.go dbRowMapper vmDispatcher":      true,
		"eval_http_server.go applyCallback applyFunction":     true,
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	seen := map[string]bool{}

	// Act
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") || programFiles[file] {
			continue
		}
		parsed, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				selector, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				instead, banned := programOnly[selector.Sel.Name]
				if base, ok := selector.X.(*ast.Ident); !banned || ok && base.Name == "native" {
					return true
				}
				site := file + " " + fn.Name.Name + " " + selector.Sel.Name
				seen[site] = true

				// Assert
				if !allowed[site] {
					t.Errorf("%s: %s acts for the program, not for the request that called the native; use %s", fset.Position(selector.Pos()), selector.Sel.Name, instead)
				}
				return true
			})
		}
	}
	for site := range allowed {
		if !seen[site] {
			t.Errorf("allowed site %q no longer exists", site)
		}
	}
}
