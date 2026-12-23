package desugar

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
)

// ScopedImportTypes gives a type imported inside a body its own alias when the file uses the same name for another type, since the VM resolves type names per file. Idempotent. It returns the native types the file names without a module.
func ScopedImportTypes(program *ast.Program) map[string]bool {
	var blocks []*ast.BlockStatement
	targets := map[string]string{}
	clashing := map[string]bool{}
	claim := func(name, target string) {
		if previous, seen := targets[name]; seen && previous != target {
			clashing[name] = true
		}
		targets[name] = target
	}
	for _, stmt := range program.Statements {
		if from, ok := stmt.(*ast.FromImportStatement); ok {
			eachImport(from, claim)
		}
	}
	ast.Inspect(program, func(node any) {
		switch n := node.(type) {
		case *ast.BlockStatement:
			if imports := ast.BlockImports(n); len(imports) > 0 {
				blocks = append(blocks, n)
				for _, from := range imports {
					eachImport(from, claim)
				}
			}
		case *ast.TypeParam:
			if n.Name != nil {
				claim(n.Name.Value, "")
			}
		}
	})
	ambient := native.AmbientNames(program)
	if len(blocks) == 0 {
		return ambient
	}
	for name := range ambient {
		target, _ := native.AmbientTypeTarget(name)
		claim(name, target)
	}
	for name := range declaredTypes(program) {
		claim(name, "")
	}
	if len(clashing) == 0 {
		return ambient
	}
	names := map[string]bool{}
	ast.Inspect(program, func(node any) {
		if ident, ok := node.(*ast.Identifier); ok {
			names[ident.Value] = true
		}
	})
	// Inner bodies first, so an outer import never claims a name an inner one rebinds.
	for i := len(blocks) - 1; i >= 0; i-- {
		for _, from := range ast.BlockImports(blocks[i]) {
			for _, item := range from.Names {
				local := item.Local()
				if item.Name == nil || !clashing[local] {
					continue
				}
				refs := ast.ImportedTypeRefs(blocks[i], from, local)
				if len(refs) == 0 {
					continue
				}
				alias := local + "_" + strings.Join(from.Path, "_")
				for names[alias] {
					alias += "_"
				}
				names[alias] = true
				for _, ref := range refs {
					ref.Name = alias
				}
				from.Names = append(from.Names, ast.FromImportName{Name: item.Name, Alias: &ast.Identifier{Token: item.Name.Token, Value: alias}})
			}
		}
	}
	return ambient
}

func eachImport(from *ast.FromImportStatement, claim func(name, target string)) {
	for _, item := range from.Names {
		if item.Name != nil {
			claim(item.Local(), strings.Join(from.Path, ".")+"."+item.Name.Value)
		}
	}
}

func declaredTypes(program *ast.Program) map[string]bool {
	names := map[string]bool{}
	for _, stmt := range program.Statements {
		if exported, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exported.Statement
		}
		switch s := stmt.(type) {
		case *ast.ClassStatement:
			names[s.Name.Value] = true
		case *ast.InterfaceStatement:
			names[s.Name.Value] = true
		case *ast.EnumStatement:
			names[s.Name.Value] = true
		case *ast.TypeAliasStatement:
			names[s.Name.Value] = true
		}
	}
	return names
}
