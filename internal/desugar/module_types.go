package desugar

import (
	"slices"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
)

// HideModuleAliases decides, once per program, which import aliases are also the path of another module or name two modules; those never qualify a type name. outer holds the imports of an earlier session, and namesOther reports an alias that is the path of a source module other than the imported one.
func HideModuleAliases(program *ast.Program, outer map[string]string, namesOther func(alias, module string) bool) {
	if program == nil || program.AliasesDecided {
		return
	}
	program.AliasesDecided = true
	bound := map[string]string{}
	bind := func(alias, module string) {
		previous, seen := bound[alias]
		bound[alias] = module
		clash := seen && previous != module
		if !clash && (seen || alias == module || (!native.IsNativeModule(alias) && (namesOther == nil || !namesOther(alias, module)))) {
			return
		}
		if program.HiddenAliases == nil {
			program.HiddenAliases = map[string]bool{}
		}
		program.HiddenAliases[alias] = true
	}
	for alias, module := range outer {
		bind(alias, module)
	}
	for _, imp := range moduleImports(program) {
		if imp.ModuleName() != "" {
			bind(imp.ModuleName(), strings.Join(imp.Path, "."))
		}
	}
}

// ModuleTypeNames spells types written through a hidden alias with their full module path, so a module path in a type names that module in every file. Idempotent.
func ModuleTypeNames(program *ast.Program, outer map[string]string) {
	HideModuleAliases(program, outer, nil)
	if program == nil || program.HiddenSpelled || len(program.HiddenAliases) == 0 {
		return
	}
	program.HiddenSpelled = true
	paths := map[string]bool{}
	for _, imp := range moduleImports(program) {
		paths[strings.Join(imp.Path, ".")] = true
	}
	(&typeSpeller{hidden: program.HiddenAliases, paths: paths, settled: map[*ast.TypeRef]bool{}}).scope(program.Statements, program, outer)
}

func moduleImports(program *ast.Program) []*ast.ImportStatement {
	var out []*ast.ImportStatement
	top, nested := program.Imports()
	for _, stmt := range slices.Concat(top, nested) {
		if imp, ok := stmt.(*ast.ImportStatement); ok {
			out = append(out, imp)
		}
	}
	return out
}

type typeSpeller struct {
	hidden map[string]bool
	// paths holds the imported module paths, which a dotted type name may spell itself.
	paths map[string]bool
	// settled refs are never renamed again: two imports can swap names.
	settled map[*ast.TypeRef]bool
}

func (s *typeSpeller) scope(statements []ast.Statement, root any, outer map[string]string) {
	aliases, own := outer, false
	for _, stmt := range statements {
		imp, ok := stmt.(*ast.ImportStatement)
		if !ok || imp.TypesSpelled || !s.hidden[imp.ModuleName()] {
			continue
		}
		if !own {
			own, aliases = true, make(map[string]string, len(outer)+1)
			for alias, module := range outer {
				aliases[alias] = module
			}
		}
		imp.TypesSpelled = true
		aliases[imp.ModuleName()] = strings.Join(imp.Path, ".")
	}
	ast.Walk(root, func(node any) bool {
		switch n := node.(type) {
		case *ast.BlockStatement:
			if any(n) != root {
				s.scope(n.Statements, n, aliases)
				return false
			}
		case *ast.MatchCase:
			// A bare case name is also read as a value, through the import it was written with.
			if leaves, ok := ast.CaseNameLeaves(n.Type); ok && n.Name == nil {
				for _, leaf := range leaves {
					if spelled, ok := s.fullName(leaf.Name, aliases); ok {
						leaf.ResolvedModule = spelled[:strings.LastIndexByte(spelled, '.')]
					}
					s.settled[leaf] = true
				}
			}
		case *ast.EnumVariantPattern:
			if spelled, ok := s.fullName(n.Enum.Value, aliases); ok {
				n.Enum = &ast.Identifier{Token: n.Enum.Token, Value: spelled}
			}
		case *ast.InfixExpression:
			if n.RightType != nil && s.spell(n.RightType, aliases) {
				n.Right = &ast.Identifier{Token: n.RightType.Token, Value: n.RightType.String()}
			}
		case *ast.TypeRef:
			s.spell(n, aliases)
		}
		return true
	})
}

// spell rewrites ref and every type inside it.
func (s *typeSpeller) spell(root *ast.TypeRef, aliases map[string]string) bool {
	changed := false
	ast.Walk(root, func(node any) bool {
		if n, ok := node.(*ast.TypeRef); ok {
			if spelled, ok := s.fullName(n.Name, aliases); ok && n.Operator == "" && !s.settled[n] {
				n.Name = spelled
				s.settled[n] = true
				changed = true
			}
		}
		return true
	})
	return changed
}

// fullName spells `alias.Type` or `alias.Enum.Variant` with the module path of a hidden alias.
func (s *typeSpeller) fullName(name string, aliases map[string]string) (string, bool) {
	alias, member, ok := strings.Cut(name, ".")
	if !ok || !s.hidden[alias] || s.paths[name[:strings.LastIndexByte(name, '.')]] && strings.Contains(member, ".") {
		return "", false
	}
	module, ok := aliases[alias]
	return module + "." + member, ok
}
