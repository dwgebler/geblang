package semantic

import (
	"strings"

	"geblang/internal/ast"
)

// EnableUnsetFieldWarnings turns on the check-only unset-field warning.
func (a *Analyzer) EnableUnsetFieldWarnings() {
	a.unsetFieldWarnings = true
}

// warnUnsetClassFields flags non-nullable class-typed fields with no initialiser that no constructor of the class or a parent assigns.
func (a *Analyzer) warnUnsetClassFields(stmts []ast.Statement) {
	if !a.unsetFieldWarnings {
		return
	}
	classes := map[string]*ast.ClassStatement{}
	var order []*ast.ClassStatement
	for _, stmt := range stmts {
		if exp, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exp.Statement
		}
		if class, ok := stmt.(*ast.ClassStatement); ok && class.Name != nil {
			classes[class.Name.Value] = class
			order = append(order, class)
		}
	}
	for _, class := range order {
		assigned, ok := constructorAssignedFields(class, classes)
		if !ok {
			continue
		}
		for _, member := range class.Members {
			field, isField := member.(*ast.DeclarationStatement)
			if !isField || field.Name == nil || field.Value != nil || strings.HasPrefix(field.Kind, "static") {
				continue
			}
			if assigned[field.Name.Value] || !a.isClassTypedField(field.Type, class) {
				continue
			}
			a.ruleWarningAt(field.Name.Token, "unset-field", "%s.%s has no initialiser and no constructor assigns it, so it stays null; give it a default, assign it in a constructor, or declare it ?%s", class.Name.Value, field.Name.Value, field.Type.String())
		}
	}
}

// constructorAssignedFields collects `this.<field> = ...` targets in the constructors of class and its ancestors; ok is false when none declares a constructor (a data class filled by parseAs or row mapping), an ancestor is not in this file, or a class decorator may supply construction.
func constructorAssignedFields(class *ast.ClassStatement, classes map[string]*ast.ClassStatement) (map[string]bool, bool) {
	assigned := map[string]bool{}
	seen := map[string]bool{}
	hasConstructor := false
	for current := class; current != nil; {
		if len(current.Decorators) > 0 || seen[current.Name.Value] {
			return nil, false
		}
		seen[current.Name.Value] = true
		for _, member := range current.Members {
			method, ok := member.(*ast.FunctionStatement)
			if !ok || method.Static || method.Name == nil || method.Name.Value != current.Name.Value {
				continue
			}
			hasConstructor = true
			ast.Inspect(method.Body, func(node any) {
				assign, ok := node.(*ast.AssignmentExpression)
				if !ok {
					return
				}
				if selector, ok := assign.Left.(*ast.SelectorExpression); ok {
					if this, ok := selector.Object.(*ast.Identifier); ok && this.Value == "this" {
						assigned[selector.Name.Value] = true
					}
				}
			})
		}
		if current.Extends == nil {
			break
		}
		parent, ok := classes[current.Extends.Name]
		if !ok {
			return nil, false
		}
		current = parent
	}
	return assigned, hasConstructor
}

func (a *Analyzer) isClassTypedField(ref *ast.TypeRef, owner *ast.ClassStatement) bool {
	if ref == nil || ref.Nullable || ref.Operator != "" || ref.ListAlias {
		return false
	}
	for _, param := range owner.Generics {
		if param != nil && param.Name != nil && param.Name.Value == ref.Name {
			return false
		}
	}
	if _, alias := a.aliases[strings.ToLower(ref.Name)]; alias {
		return false
	}
	if _, ok := a.classes[ref.Name]; ok {
		return true
	}
	if _, ok := a.interfaces[ref.Name]; ok {
		return true
	}
	if _, ok := a.enums[ref.Name]; ok {
		return true
	}
	if strings.Contains(ref.Name, ".") && a.classSurface != nil {
		_, resolved := a.classSurface(ref.Name)
		return resolved
	}
	return false
}
