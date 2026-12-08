package check

import (
	"fmt"
	"sort"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
)

// checkQualifiedDecorators warns when a module-qualified decorator on a function, method, enum method or class names a function of that module, since both runtimes keep it as metadata and never call it.
func checkQualifiedDecorators(file string, program *ast.Program, opts Options) []Diagnostic {
	aliases := collectImportAliases(program)
	for name := range collectDeclaredNames(program) {
		delete(aliases, name)
	}
	if len(aliases) == 0 {
		return nil
	}
	cache := opts.ModuleCache
	if cache == nil {
		cache = NewModuleCache()
	}
	var diags []Diagnostic
	check := func(decorators []ast.Decorator) {
		for _, d := range decorators {
			if d.Name == nil {
				continue
			}
			dot := strings.LastIndex(d.Name.Value, ".")
			if dot < 0 {
				continue
			}
			qualifier, member := d.Name.Value[:dot], d.Name.Value[dot+1:]
			alias, ok := aliases[qualifier]
			if !ok || !moduleDeclaresFunction(alias, member, opts, cache) {
				continue
			}
			diags = append(diags, Diagnostic{
				File: file, Line: d.Token.Line, Column: d.Token.Column,
				Severity: SeverityWarning, Rule: "decorator",
				Message: fmt.Sprintf("@%s is metadata only and never calls %s.%s; use `from %s import %s` and @%s to apply it", d.Name.Value, qualifier, member, alias.canonical, member, member),
			})
		}
	}
	var visit func(stmts []ast.Statement)
	visit = func(stmts []ast.Statement) {
		for _, stmt := range stmts {
			if exp, ok := stmt.(*ast.ExportStatement); ok {
				stmt = exp.Statement
			}
			switch s := stmt.(type) {
			case *ast.FunctionStatement:
				check(s.Decorators)
			case *ast.ClassStatement:
				check(s.Decorators)
				members := s.Members
				if s.Destructor != nil {
					members = append(append([]ast.Statement{}, members...), s.Destructor)
				}
				for _, member := range members {
					if fn, ok := member.(*ast.FunctionStatement); ok {
						check(fn.Decorators)
					}
				}
			case *ast.EnumStatement:
				for _, fn := range s.Methods {
					check(fn.Decorators)
				}
			}
		}
	}
	visit(program.Statements)
	(&astVisitor{block: func(block *ast.BlockStatement) { visit(block.Statements) }}).program(program)
	sort.SliceStable(diags, func(i, j int) bool {
		return diags[i].Line < diags[j].Line || (diags[i].Line == diags[j].Line && diags[i].Column < diags[j].Column)
	})
	return diags
}

// moduleDeclaresFunction reports whether the imported module exports member as a function whose first parameter can take the decorated target.
func moduleDeclaresFunction(alias importAlias, member string, opts Options, cache *ModuleCache) bool {
	if alias.native {
		mod, _ := native.StdlibModuleDoc(alias.canonical)
		if doc, ok := mod.Functions[member]; ok && len(doc.Params) > 0 {
			if fields := strings.Fields(doc.Params[0]); len(fields) > 0 && acceptsTarget(fields[0]) {
				return true
			}
		}
	}
	if opts.Resolver == nil {
		return false
	}
	path, err := opts.Resolver.Resolve(alias.canonical)
	if err != nil {
		return false
	}
	prog, _, err := cache.load(path)
	if err != nil || prog == nil {
		return false
	}
	for _, stmt := range prog.Statements {
		exp, ok := stmt.(*ast.ExportStatement)
		if !ok {
			continue
		}
		fn, ok := exp.Statement.(*ast.FunctionStatement)
		if !ok || fn.Name == nil || fn.Name.Value != member || len(fn.Parameters) == 0 {
			continue
		}
		if first := fn.Parameters[0].Type; first == nil || acceptsTarget(first.Name) {
			return true
		}
	}
	return false
}

// acceptsTarget reports whether a parameter of the named type can receive a function or class value.
func acceptsTarget(typeName string) bool {
	switch strings.ToLower(strings.TrimPrefix(typeName, "?")) {
	case "any", "callable", "func", "function":
		return true
	}
	return false
}
