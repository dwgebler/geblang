package check

import (
	"fmt"
	"strings"

	"geblang/internal/ast"
)

// checkCrossModuleInterfaceFields applies the duplicate-field rule to interface chains that cross a module boundary; same-module chains are the analyzer's.
func checkCrossModuleInterfaceFields(file string, program *ast.Program, opts Options) []Diagnostic {
	cache := opts.ModuleCache
	if cache == nil {
		cache = NewModuleCache()
	}
	r := &linkKindResolver{opts: opts, cache: cache, programs: map[string]*ast.Program{"": program}}
	var diags []Diagnostic
	for _, stmt := range program.Statements {
		if exported, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exported.Statement
		}
		class, ok := stmt.(*ast.ClassStatement)
		if !ok {
			continue
		}
		if message := r.interfaceFieldConflict(class); message != "" {
			diags = append(diags, Diagnostic{File: file, Line: class.Token.Line, Column: class.Token.Column, Severity: SeverityError, Rule: "type", Message: message})
		}
	}
	return diags
}

func (r *linkKindResolver) interfaceFieldConflict(class *ast.ClassStatement) string {
	own := map[string]bool{}
	for _, member := range class.Members {
		if decl, ok := member.(*ast.DeclarationStatement); ok && decl.Name != nil && !strings.HasPrefix(decl.Kind, "static") {
			own[strings.ToLower(decl.Name.Value)] = true
		}
	}
	type source struct {
		iface, typ, module string
	}
	sources := map[string]source{}
	visited := map[*ast.InterfaceStatement]bool{}
	conflict := ""
	var walk func(module, name string, depth int)
	walk = func(module, name string, depth int) {
		iface, declModule := r.interfaceDecl(module, name, depth)
		if iface == nil || visited[iface] || conflict != "" {
			return
		}
		visited[iface] = true
		for _, field := range iface.Fields {
			if field == nil || field.Name == nil || field.Type == nil {
				continue
			}
			key := strings.ToLower(field.Name.Value)
			if own[key] {
				continue
			}
			typ := field.Type.String()
			if prev, seen := sources[key]; seen {
				if prev.typ != typ && (prev.module != "" || declModule != "") {
					conflict = fmt.Sprintf("class %s inherits field %s from %s (%s) and %s (%s) with conflicting types", class.Name.Value, field.Name.Value, prev.iface, prev.typ, iface.Name.Value, typ)
					return
				}
				continue
			}
			sources[key] = source{iface: iface.Name.Value, typ: typ, module: declModule}
		}
		for _, parent := range iface.Parents {
			walk(declModule, parent.Name, depth+1)
		}
	}
	for _, ref := range class.Implements {
		walk("", ref.Name, 0)
	}
	return conflict
}

// interfaceDecl resolves name as seen from module to its interface declaration and declaring module.
func (r *linkKindResolver) interfaceDecl(module, name string, depth int) (*ast.InterfaceStatement, string) {
	program := r.program(module)
	if program == nil || depth > 16 {
		return nil, ""
	}
	if base, _, generic := strings.Cut(name, "<"); generic {
		name = strings.TrimSpace(base)
	}
	if prefix, member, qualified := cutLastDot(name); qualified {
		for _, stmt := range program.Statements {
			if imp, ok := stmt.(*ast.ImportStatement); ok && imp.TypeQualifier() == prefix {
				return r.interfaceDecl(strings.Join(imp.Path, "."), member, depth+1)
			}
		}
		return nil, ""
	}
	for _, stmt := range program.Statements {
		if exported, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exported.Statement
		}
		switch s := stmt.(type) {
		case *ast.InterfaceStatement:
			if s.Name.Value == name {
				return s, module
			}
		case *ast.TypeAliasStatement:
			if s.Name.Value == name && s.Type != nil && s.Type.Operator == "" {
				return r.interfaceDecl(module, s.Type.Name, depth+1)
			}
		case *ast.FromImportStatement:
			for _, item := range s.Names {
				if item.Name != nil && item.Local() == name {
					return r.interfaceDecl(strings.Join(s.Path, "."), item.Name.Value, depth+1)
				}
			}
		}
	}
	return nil, ""
}
