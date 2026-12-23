package check

import (
	"fmt"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/token"
)

// lintAmbientTypes warns about native types named without an import; scope is the whole analysed program, which may include a module under test.
func lintAmbientTypes(file string, program, scope *ast.Program) []Diagnostic {
	owners := native.AmbientTypeOwners()
	declared := typeNamesDeclaredAnywhere(scope)
	var values map[string]bool
	isValue := func(name string) bool {
		if values == nil {
			values = collectDeclaredNames(scope)
		}
		return values[name]
	}
	aliases := collectImportAliases(program)
	var diags []Diagnostic
	warn := func(tok token.Token, name string) {
		modules := owners[name]
		if len(modules) == 0 || declared[name] {
			return
		}
		diags = append(diags, Diagnostic{
			File: file, Line: tok.Line, Column: tok.Column, Severity: SeverityWarning, Rule: "ambient-type",
			Message: ambientTypeMessage(name, ambientTypeFixes(name, modules, aliases, isValue)),
		})
	}
	caseNames := map[*ast.TypeRef]bool{}
	ast.Inspect(program, func(node any) {
		switch n := node.(type) {
		case *ast.MatchCase:
			if leaves, ok := ast.CaseNameLeaves(n.Type); ok && n.Name == nil {
				for _, leaf := range leaves {
					caseNames[leaf] = true
				}
			}
			for _, alternate := range n.Alternates {
				if ident, ok := alternate.(*ast.Identifier); ok && !isValue(ident.Value) {
					warn(ident.Token, ident.Value)
				}
			}
		case *ast.TypeRef:
			name := strings.TrimPrefix(n.Name, "?")
			if !caseNames[n] || !isValue(name) {
				warn(n.Token, name)
			}
		}
	})
	return withoutRepeatedDiagnostics(diags)
}

func ambientTypeMessage(name string, fixes []AmbientTypeFix) string {
	if len(fixes) > 1 {
		modules := make([]string, len(fixes))
		for i, fix := range fixes {
			modules[i] = fix.Module
		}
		return fmt.Sprintf("%s is declared by %s; import one and qualify it", name, strings.Join(modules, " and "))
	}
	fix := fixes[0]
	message := fmt.Sprintf("%s is %s.%s; ", name, fix.Module, name)
	switch {
	case fix.Import == "":
		return message + "write " + fix.Replacement
	case fix.Replacement == name:
		return message + "add '" + fix.Import + "'"
	default:
		return message + "add '" + fix.Import + "' and write " + fix.Replacement
	}
}

func typeNamesDeclaredAnywhere(program *ast.Program) map[string]bool {
	names := map[string]bool{}
	add := func(name *ast.Identifier) {
		if name != nil {
			names[name.Value] = true
		}
	}
	ast.Inspect(program, func(node any) {
		switch n := node.(type) {
		case *ast.ClassStatement:
			add(n.Name)
		case *ast.InterfaceStatement:
			add(n.Name)
		case *ast.EnumStatement:
			add(n.Name)
		case *ast.TypeAliasStatement:
			add(n.Name)
		case *ast.TypeParam:
			add(n.Name)
		case *ast.FromImportStatement:
			for _, item := range n.Names {
				if item.Name != nil {
					names[item.Local()] = true
				}
			}
		}
	})
	return names
}
