package check

import (
	"fmt"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/semantic"
)

// checkInstanceofTypes flags instanceof and case names that resolve to nothing; an unresolvable import makes it bail silently.
func checkInstanceofTypes(file string, program *ast.Program, opts Options) []Diagnostic {
	cache := opts.ModuleCache
	if cache == nil {
		cache = NewModuleCache()
	}
	importedExports := map[string]struct{}{}
	collector := &crossTypeCollector{aliases: collectImportAliases(program), opts: opts, cache: cache}
	for _, alias := range collector.aliases {
		exports, ok := resolveExportSet(alias.canonical, alias.native, opts, cache)
		if !ok {
			return nil
		}
		for name := range exports {
			importedExports[name] = struct{}{}
		}
		for name := range collector.typeAliasNames(alias) {
			importedExports[name] = struct{}{}
		}
	}
	declared := collectLocalTypeNames(program)
	// Generic names are collected file-wide, an over-approximation of scope.
	generics := map[string]bool{}
	var refs, caseNames []*ast.TypeRef
	importedNames := map[string]bool{}
	(&astVisitor{
		imports: func(stmt ast.Statement) {
			switch s := stmt.(type) {
			case *ast.ImportStatement:
				importedNames[s.ModuleName()] = true
			case *ast.FromImportStatement:
				for _, item := range s.Names {
					importedNames[item.Local()] = true
				}
			}
		},
		cases: func(cases []ast.MatchCase) {
			for _, clause := range cases {
				if leaves, ok := ast.CaseNameLeaves(clause.Type); ok && clause.Name == nil {
					caseNames = append(caseNames, leaves...)
				}
				for _, alt := range clause.Alternates {
					if ident, ok := alt.(*ast.Identifier); ok {
						caseNames = append(caseNames, &ast.TypeRef{Token: ident.Token, Name: ident.Value})
					}
				}
			}
		},
		typeParams: func(params []*ast.TypeParam) {
			for _, param := range params {
				if param != nil && param.Name != nil {
					generics[param.Name.Value] = true
				}
			}
		},
		expr: func(expr ast.Expression) {
			if infix, ok := expr.(*ast.InfixExpression); ok && infix.RightType != nil {
				refs = append(refs, infix.RightType)
			}
		},
	}).program(program)
	var diags []Diagnostic
	var flagLeaf func(ref *ast.TypeRef)
	flagLeaf = func(ref *ast.TypeRef) {
		if ref == nil {
			return
		}
		if ref.Operator != "" {
			flagLeaf(ref.Left)
			flagLeaf(ref.Right)
			return
		}
		for _, arg := range ref.NestedTypes() {
			flagLeaf(arg)
		}
		name := strings.TrimPrefix(ref.Name, "?")
		if name == "" || strings.Contains(name, ".") {
			return
		}
		if semantic.IsAmbientTypeName(name) || declared[name] || generics[name] || importedNames[name] {
			return
		}
		if _, ok := importedExports[name]; ok {
			return
		}
		diags = append(diags, Diagnostic{
			Line: ref.Token.Line, Column: ref.Token.Column,
			Severity: SeverityError, Rule: "type",
			Message: fmt.Sprintf("unknown type %q in instanceof", name),
		})
	}
	for _, ref := range refs {
		flagLeaf(ref)
	}
	if len(caseNames) > 0 {
		values := collectDeclaredNames(program)
		enumVariants := map[string]map[string]bool{}
		for _, stmt := range program.Statements {
			if export, ok := stmt.(*ast.ExportStatement); ok {
				stmt = export.Statement
			}
			switch decl := stmt.(type) {
			case *ast.FunctionStatement:
				if decl.Name != nil {
					values[decl.Name.Value] = true
				}
			case *ast.EnumStatement:
				if decl.Name != nil {
					variants := map[string]bool{}
					for _, variant := range decl.Variants {
						if variant.Name != nil {
							variants[variant.Name.Value] = true
						}
					}
					enumVariants[decl.Name.Value] = variants
				}
			}
		}
		for _, ref := range caseNames {
			name := ref.Name
			if head, member, dotted := strings.Cut(name, "."); dotted {
				if variants, isEnum := enumVariants[head]; isEnum && !values[head] && !strings.Contains(member, ".") && !variants[member] {
					diags = append(diags, Diagnostic{
						Line: ref.Token.Line, Column: ref.Token.Column,
						Severity: SeverityError, Rule: "type",
						Message: fmt.Sprintf("enum %s has no variant %s", head, member),
					})
					continue
				}
				if _, isModule := collector.aliases[head]; isModule || values[head] || declared[head] || importedNames[head] {
					continue
				}
				name = head
			}
			if values[name] || importedNames[name] || semantic.IsAmbientTypeName(name) || declared[name] || generics[name] {
				continue
			}
			if _, ok := importedExports[name]; ok {
				continue
			}
			diags = append(diags, Diagnostic{
				Line: ref.Token.Line, Column: ref.Token.Column,
				Severity: SeverityError, Rule: "type",
				Message: fmt.Sprintf("unknown type or value %q in case pattern", name),
			})
		}
	}
	return diagsWithFile(diags, file)
}

// collectLocalTypeNames gathers the file's declared type names (classes,
// interfaces, enums, aliases) plus from-import bound names.
func collectLocalTypeNames(program *ast.Program) map[string]bool {
	names := map[string]bool{}
	var add func(stmt ast.Statement)
	add = func(stmt ast.Statement) {
		switch s := stmt.(type) {
		case *ast.ExportStatement:
			add(s.Statement)
		case *ast.ClassStatement:
			if s.Name != nil {
				names[s.Name.Value] = true
			}
		case *ast.InterfaceStatement:
			if s.Name != nil {
				names[s.Name.Value] = true
			}
		case *ast.EnumStatement:
			if s.Name != nil {
				names[s.Name.Value] = true
			}
		case *ast.TypeAliasStatement:
			if s.Name != nil {
				names[s.Name.Value] = true
			}
		case *ast.FromImportStatement:
			for _, n := range s.Names {
				if n.Alias != nil {
					names[n.Alias.Value] = true
				} else if n.Name != nil {
					names[n.Name.Value] = true
				}
			}
		}
	}
	for _, stmt := range program.Statements {
		add(stmt)
	}
	return names
}
