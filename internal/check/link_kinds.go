package check

import (
	"fmt"
	"strings"

	"geblang/internal/ast"
)

// checkCrossModuleLinkKinds flags `extends` naming an imported interface, `implements` naming an imported class, and either naming an unexported type.
func checkCrossModuleLinkKinds(file string, program *ast.Program, opts Options) []Diagnostic {
	cache := opts.ModuleCache
	if cache == nil {
		cache = NewModuleCache()
	}
	r := &linkKindResolver{opts: opts, cache: cache, programs: map[string]*ast.Program{"": program}}
	var diags []Diagnostic
	hidden := func(ref *ast.TypeRef, format string) bool {
		if !r.hidden("", ref.Name, 0) {
			return false
		}
		diags = append(diags, Diagnostic{File: file, Line: ref.Token.Line, Column: ref.Token.Column, Severity: SeverityError, Rule: "type", Message: fmt.Sprintf(format, ref.Name)})
		return true
	}
	report := func(ref *ast.TypeRef, wantClass bool) {
		format := "interface %q is not declared"
		if wantClass {
			format = "parent class %q is not declared"
		}
		if hidden(ref, format) {
			return
		}
		kind, crossed := r.kind("", ref.Name, 0)
		if !crossed {
			return
		}
		message := ""
		if wantClass && kind == "interface" {
			message = fmt.Sprintf("%q is not a class", ref.Name)
		} else if !wantClass && kind == "class" {
			message = fmt.Sprintf("%q is not an interface", ref.Name)
		}
		if message != "" {
			diags = append(diags, Diagnostic{File: file, Line: ref.Token.Line, Column: ref.Token.Column, Severity: SeverityError, Rule: "type", Message: message})
		}
	}
	for _, stmt := range program.Statements {
		if exported, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exported.Statement
		}
		if iface, ok := stmt.(*ast.InterfaceStatement); ok {
			for _, parent := range iface.Parents {
				if hidden(parent, "parent interface %q is not declared") {
					continue
				}
				if kind, crossed := r.kind("", parent.Name, 0); crossed && kind == "class" {
					diags = append(diags, Diagnostic{File: file, Line: parent.Token.Line, Column: parent.Token.Column, Severity: SeverityError, Rule: "type", Message: fmt.Sprintf("%q is not an interface", parent.Name)})
				}
			}
			continue
		}
		class, ok := stmt.(*ast.ClassStatement)
		if !ok {
			continue
		}
		if class.Extends != nil {
			report(class.Extends, true)
		}
		for _, iface := range class.Implements {
			report(iface, false)
		}
	}
	return diags
}

type linkKindResolver struct {
	opts     Options
	cache    *ModuleCache
	programs map[string]*ast.Program
}

func (r *linkKindResolver) program(module string) *ast.Program {
	if p, seen := r.programs[module]; seen {
		return p
	}
	var p *ast.Program
	if r.opts.Resolver != nil && !IsNativeImport(module) {
		if path, err := r.opts.Resolver.Resolve(module); err == nil {
			if loaded, _, err := r.cache.load(path); err == nil {
				p = loaded
			}
		}
	}
	if p == nil && IsNativeImport(module) {
		p = nativeInterfaceProgram(module)
	}
	r.programs[module] = p
	return p
}

// kind resolves name as seen from module to "class" or "interface"; crossed reports that it came from another module.
func (r *linkKindResolver) kind(module, name string, depth int) (string, bool) {
	program := r.program(module)
	if program == nil || depth > 16 {
		return "", false
	}
	if base, _, generic := strings.Cut(name, "<"); generic {
		name = strings.TrimSpace(base)
	}
	if prefix, member, qualified := cutLastDot(name); qualified {
		for _, stmt := range program.Statements {
			if imp, ok := stmt.(*ast.ImportStatement); ok && imp.TypeQualifier() == prefix {
				kind, _ := r.kind(strings.Join(imp.Path, "."), member, depth+1)
				return kind, kind != ""
			}
		}
		return "", false
	}
	for _, stmt := range program.Statements {
		if exported, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exported.Statement
		}
		switch s := stmt.(type) {
		case *ast.ClassStatement:
			if s.Name.Value == name {
				return "class", false
			}
		case *ast.InterfaceStatement:
			if s.Name.Value == name {
				return "interface", false
			}
		case *ast.TypeAliasStatement:
			if s.Name.Value == name && s.Type != nil && s.Type.Operator == "" {
				return r.kind(module, s.Type.Name, depth+1)
			}
		case *ast.FromImportStatement:
			for _, item := range s.Names {
				if item.Name != nil && item.Local() == name {
					kind, _ := r.kind(strings.Join(s.Path, "."), item.Name.Value, depth+1)
					return kind, kind != ""
				}
			}
		}
	}
	return "", false
}

// hidden reports a qualified name that reaches a class or interface its module declares without exporting.
func (r *linkKindResolver) hidden(module, name string, depth int) bool {
	program := r.program(module)
	if program == nil || depth > 16 {
		return false
	}
	if base, _, generic := strings.Cut(name, "<"); generic {
		name = strings.TrimSpace(base)
	}
	prefix, member, qualified := cutLastDot(name)
	for _, stmt := range program.Statements {
		if exported, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exported.Statement
		}
		switch s := stmt.(type) {
		case *ast.TypeAliasStatement:
			if !qualified && s.Name.Value == name && s.Type != nil && s.Type.Operator == "" {
				return r.hidden(module, s.Type.Name, depth+1)
			}
		case *ast.ImportStatement:
			if qualified && s.TypeQualifier() == prefix {
				return r.hiddenMember(strings.Join(s.Path, "."), member, depth+1)
			}
		case *ast.FromImportStatement:
			for _, item := range s.Names {
				if !qualified && item.Name != nil && item.Local() == name {
					return r.hiddenMember(strings.Join(s.Path, "."), item.Name.Value, depth+1)
				}
			}
		}
	}
	return false
}

func (r *linkKindResolver) hiddenMember(module, name string, depth int) bool {
	program := r.program(module)
	if program == nil || depth > 16 {
		return false
	}
	for _, stmt := range program.Statements {
		exported := false
		if wrapped, ok := stmt.(*ast.ExportStatement); ok {
			stmt, exported = wrapped.Statement, true
		}
		switch s := stmt.(type) {
		case *ast.ClassStatement:
			if s.Name.Value == name {
				return !exported
			}
		case *ast.InterfaceStatement:
			if s.Name.Value == name {
				return !exported
			}
		case *ast.TypeAliasStatement:
			if s.Name.Value != name || !exported || s.Type == nil || s.Type.Operator != "" {
				continue
			}
			target, _, _ := strings.Cut(s.Type.Name, "<")
			target = strings.TrimSpace(target)
			if _, _, qualified := cutLastDot(target); qualified {
				return r.hidden(module, target, depth+1)
			}
			return r.hiddenMember(module, target, depth+1)
		}
	}
	return false
}

func cutLastDot(name string) (string, string, bool) {
	dot := strings.LastIndex(name, ".")
	if dot <= 0 || dot == len(name)-1 {
		return "", "", false
	}
	return name[:dot], name[dot+1:], true
}
