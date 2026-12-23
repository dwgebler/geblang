package native

import "geblang/internal/ast"

// AmbientNames lists the native type names program writes without a module, leaving out references that a body's import gives another type.
func AmbientNames(program *ast.Program) map[string]bool {
	names := map[string]bool{}
	imported := map[*ast.TypeRef]bool{}
	var refs []*ast.TypeRef
	ast.Inspect(program, func(node any) {
		switch n := node.(type) {
		case *ast.BlockStatement:
			eachAmbientBodyImport(n, func(from *ast.FromImportStatement, local string) {
				for _, ref := range ast.ImportedTypeRefs(n, from, local) {
					imported[ref] = true
				}
			})
		case *ast.TypeRef:
			if IsAmbientNativeType(n.Name) {
				refs = append(refs, n)
			}
		}
	})
	for _, ref := range refs {
		if !imported[ref] {
			names[ref.Name] = true
		}
	}
	return names
}

func eachAmbientBodyImport(block *ast.BlockStatement, visit func(from *ast.FromImportStatement, local string)) {
	for _, from := range ast.BlockImports(block) {
		for _, item := range from.Names {
			if local := item.Local(); item.Name != nil && IsAmbientNativeType(local) {
				visit(from, local)
			}
		}
	}
}
