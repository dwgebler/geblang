package check

import (
	"fmt"
	"strings"

	"geblang/internal/ast"
)

// checkCrossModuleInterfaceDefaults reports a class or enum inheriting defaults of one name from two unrelated interfaces when a chain crosses a module boundary; the compiler reports same-module chains.
func checkCrossModuleInterfaceDefaults(file string, program *ast.Program, opts Options) []Diagnostic {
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
		var kind, name string
		var implements []*ast.TypeRef
		var line, column int
		own := map[string]bool{}
		switch s := stmt.(type) {
		case *ast.ClassStatement:
			kind, name, implements, line, column = "class", s.Name.Value, s.Implements, s.Token.Line, s.Token.Column
			for _, member := range s.Members {
				if fn, ok := member.(*ast.FunctionStatement); ok && fn.Name != nil {
					own[strings.ToLower(fn.Name.Value)] = true
				}
			}
		case *ast.EnumStatement:
			kind, name, implements, line, column = "enum", s.Name.Value, s.Implements, s.Token.Line, s.Token.Column
			for _, fn := range s.Methods {
				if fn.Name != nil {
					own[strings.ToLower(fn.Name.Value)] = true
				}
			}
		default:
			continue
		}
		if message := r.interfaceDefaultConflict(kind, name, implements, own); message != "" {
			diags = append(diags, Diagnostic{File: file, Line: line, Column: column, Severity: SeverityError, Rule: "type", Message: message})
		}
	}
	return diags
}

type defaultSource struct {
	iface  *ast.InterfaceStatement
	module string
	method string
}

func (r *linkKindResolver) interfaceDefaultConflict(kind, name string, implements []*ast.TypeRef, own map[string]bool) string {
	chosen := map[string]defaultSource{}
	for _, ref := range implements {
		for _, candidate := range r.inheritedDefaults("", ref.Name, 0, map[*ast.InterfaceStatement]bool{}) {
			key := strings.ToLower(candidate.method)
			if own[key] {
				continue
			}
			prev, seen := chosen[key]
			if !seen || prev.iface == candidate.iface {
				if !seen {
					chosen[key] = candidate
				}
				continue
			}
			if r.interfaceExtends(prev, candidate.iface, 0) {
				continue
			}
			if !r.interfaceExtends(candidate, prev.iface, 0) {
				if prev.module == "" && candidate.module == "" {
					continue
				}
				return fmt.Sprintf("%s %s inherits multiple defaults for %s from %s and %s; %s must override", kind, name, candidate.method, prev.iface.Name.Value, candidate.iface.Name.Value, kind)
			}
			chosen[key] = candidate
		}
	}
	return ""
}

// inheritedDefaults lists the defaults name supplies, its own plus the parents' it does not redeclare.
func (r *linkKindResolver) inheritedDefaults(module, name string, depth int, visiting map[*ast.InterfaceStatement]bool) []defaultSource {
	iface, declModule := r.interfaceDecl(module, name, depth)
	if iface == nil || visiting[iface] {
		return nil
	}
	visiting[iface] = true
	defer delete(visiting, iface)
	redeclared := map[string]bool{}
	var out []defaultSource
	for _, def := range iface.Defaults {
		if def.Name != nil {
			redeclared[strings.ToLower(def.Name.Value)] = true
			out = append(out, defaultSource{iface: iface, module: declModule, method: def.Name.Value})
		}
	}
	for _, parent := range iface.Parents {
		for _, inherited := range r.inheritedDefaults(declModule, parent.Name, depth+1, visiting) {
			if !redeclared[strings.ToLower(inherited.method)] {
				out = append(out, inherited)
			}
		}
	}
	return out
}

func (r *linkKindResolver) interfaceExtends(from defaultSource, ancestor *ast.InterfaceStatement, depth int) bool {
	if depth > 16 {
		return false
	}
	for _, parent := range from.iface.Parents {
		decl, declModule := r.interfaceDecl(from.module, parent.Name, depth+1)
		if decl == nil {
			continue
		}
		if decl == ancestor || r.interfaceExtends(defaultSource{iface: decl, module: declModule}, ancestor, depth+1) {
			return true
		}
	}
	return false
}
