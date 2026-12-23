package ast

// BlockImports lists the from-imports written directly in a body.
func BlockImports(block *BlockStatement) []*FromImportStatement {
	var imports []*FromImportStatement
	for _, stmt := range block.Statements {
		if from, ok := stmt.(*FromImportStatement); ok {
			imports = append(imports, from)
		}
	}
	return imports
}

// ImportedTypeRefs lists the references to name after the import, except where a generic parameter of a nested function hides it.
func ImportedTypeRefs(block *BlockStatement, from *FromImportStatement, name string) []*TypeRef {
	after := false
	hidden := map[*TypeRef]bool{}
	var refs []*TypeRef
	for _, stmt := range block.Statements {
		if stmt == Statement(from) {
			after = true
			continue
		}
		if !after {
			continue
		}
		Inspect(stmt, func(node any) {
			switch n := node.(type) {
			case *FunctionStatement:
				for _, generic := range n.Generics {
					if generic != nil && generic.Name != nil && generic.Name.Value == name {
						Inspect(n, func(inner any) {
							if ref, ok := inner.(*TypeRef); ok {
								hidden[ref] = true
							}
						})
					}
				}
			case *TypeRef:
				if n.Name == name && !hidden[n] {
					refs = append(refs, n)
				}
			}
		})
	}
	return refs
}
