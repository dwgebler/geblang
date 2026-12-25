package evaluator

import (
	"sort"
	"strings"

	"geblang/internal/ast"
)

// sessionDeclarations maps each name to the statement that last bound it, with the order of those statements.
type sessionDeclarations struct {
	latest map[string]ast.Statement
	order  []string
}

// namedDeclarations calls visit for each name stmt binds, with a statement that binds that name alone.
func namedDeclarations(stmt ast.Statement, visit func(name string, stmt ast.Statement)) {
	switch stmt := stmt.(type) {
	case *ast.ExportStatement:
		namedDeclarations(stmt.Statement, visit)
	case *ast.ClassStatement:
		visit(stmt.Name.Value, stmt)
	case *ast.InterfaceStatement:
		visit(stmt.Name.Value, stmt)
	case *ast.EnumStatement:
		visit(stmt.Name.Value, stmt)
	case *ast.TypeAliasStatement:
		visit(stmt.Name.Value, stmt)
	case *ast.FromImportStatement:
		for _, item := range stmt.Names {
			single := *stmt
			single.Names = []ast.FromImportName{item}
			visit(item.Local(), &single)
		}
	}
}

// trackDeclarations returns a function that records which declarations of program took effect, however the line ended.
func (s *Session) trackDeclarations(program *ast.Program) func() {
	type binding struct {
		bound bool
		alias *ast.TypeRef
	}
	binds := func(name string) binding {
		_, bound := s.env.Get(name)
		alias, _ := s.env.GetTypeAlias(name)
		return binding{bound, alias}
	}
	before := map[string]binding{}
	for _, stmt := range program.Statements {
		namedDeclarations(stmt, func(name string, _ ast.Statement) { before[name] = binds(name) })
	}
	if len(before) == 0 {
		return func() {}
	}
	return func() {
		for _, stmt := range program.Statements {
			namedDeclarations(stmt, func(name string, stmt ast.Statement) {
				if binds(name) != before[name] {
					s.declared.record(name, stmt)
				}
			})
		}
	}
}

func (d *sessionDeclarations) record(name string, stmt ast.Statement) {
	if d.latest == nil {
		d.latest = map[string]ast.Statement{}
	}
	d.latest[name] = stmt
	for i, known := range d.order {
		if known == name {
			d.order = append(d.order[:i], d.order[i+1:]...)
			break
		}
	}
	d.order = append(d.order, name)
}

// ImportStatements restates the imports earlier lines made that are still bound.
func (s *Session) ImportStatements() []ast.Statement {
	var out []ast.Statement
	names := s.env.Names()
	sort.Strings(names)
	for _, name := range names {
		if module, ok := s.env.GetModule(name); ok && module.Canonical != "" {
			out = append(out, &ast.ImportStatement{Path: strings.Split(module.Canonical, "."), Alias: &ast.Identifier{Value: name}})
		}
	}
	for _, name := range s.declared.order {
		if from, ok := s.declared.latest[name].(*ast.FromImportStatement); ok {
			out = append(out, from)
		}
	}
	return out
}

// Types returns the type declarations of earlier lines that are in force.
func (s *Session) Types() []ast.Statement {
	var out []ast.Statement
	for _, name := range s.declared.order {
		if _, imported := s.declared.latest[name].(*ast.FromImportStatement); !imported {
			out = append(out, s.declared.latest[name])
		}
	}
	return out
}
