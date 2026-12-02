package ast

import "strings"

// NormalizeBuiltinTypeCase lower-cases a type written as a built-in name in another case unless the program declares or from-imports a type under exactly that name.
func NormalizeBuiltinTypeCase(program *Program) {
	if program == nil || !program.CaseVariantTypes {
		return
	}
	program.CaseVariantTypes = false
	user := UserTypeNames(program)
	var instanceofs []*InfixExpression
	Inspect(program, func(node any) {
		switch n := node.(type) {
		case *TypeRef:
			if n.Operator == "" && n.Name != strings.ToLower(n.Name) && IsBuiltinTypeName(n.Name) && !user[n.Name] {
				n.Name = strings.ToLower(n.Name)
			}
		case *InfixExpression:
			if n.RightType != nil {
				instanceofs = append(instanceofs, n)
			}
		}
	})
	for _, expr := range instanceofs {
		if ident, ok := expr.Right.(*Identifier); ok {
			ident.Value = expr.RightType.String()
		}
	}
}

// UserTypeNames collects the class, interface and enum names a program declares or from-imports.
func UserTypeNames(program *Program) map[string]bool {
	names := map[string]bool{}
	for _, stmt := range program.Statements {
		if exported, ok := stmt.(*ExportStatement); ok {
			stmt = exported.Statement
		}
		switch s := stmt.(type) {
		case *ClassStatement:
			names[s.Name.Value] = true
		case *InterfaceStatement:
			names[s.Name.Value] = true
		case *EnumStatement:
			names[s.Name.Value] = true
		case *FromImportStatement:
			for _, item := range s.Names {
				if item.Name != nil {
					names[item.Local()] = true
				}
			}
		}
	}
	return names
}
