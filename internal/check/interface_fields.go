package check

import (
	"fmt"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/runtime"
	"geblang/internal/typealias"
)

// checkCrossModuleInterfaceFields applies the duplicate-field rule to interface chains that cross a module boundary; same-module chains are the analyzer's.
func checkCrossModuleInterfaceFields(file string, program *ast.Program, opts Options) []Diagnostic {
	cache := opts.ModuleCache
	if cache == nil {
		cache = NewModuleCache()
	}
	r := &linkKindResolver{opts: opts, cache: cache, programs: map[string]*ast.Program{"": program}}
	resolve := r.typeResolver()
	var diags []Diagnostic
	for _, stmt := range program.Statements {
		if exported, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exported.Statement
		}
		class, ok := stmt.(*ast.ClassStatement)
		if !ok {
			continue
		}
		if message := r.interfaceFieldConflict(class, resolve); message != "" {
			diags = append(diags, Diagnostic{File: file, Line: class.Token.Line, Column: class.Token.Column, Severity: SeverityError, Rule: "type", Message: message})
		}
	}
	return diags
}

func (r *linkKindResolver) interfaceFieldConflict(class *ast.ClassStatement, resolve func(module string, ref *ast.TypeRef) *ast.TypeRef) string {
	own := map[string]bool{}
	for _, member := range class.Members {
		if decl, ok := member.(*ast.DeclarationStatement); ok && decl.Name != nil && !strings.HasPrefix(decl.Kind, "static") {
			own[strings.ToLower(decl.Name.Value)] = true
		}
	}
	sources := map[string]runtime.InterfaceFieldSource{}
	modules := map[string]string{}
	visited := map[string]bool{}
	entered := map[*ast.InterfaceStatement]bool{}
	conflict := ""
	var walk func(module string, ref *ast.TypeRef, ownerParams []string, outer runtime.InterfaceArguments, depth int)
	walk = func(module string, ref *ast.TypeRef, ownerParams []string, outer runtime.InterfaceArguments, depth int) {
		argModule, args := module, ref.Arguments
		iface, declModule := r.interfaceDeclVia(module, ref.Name, depth, func(aliasModule string, alias *ast.TypeRef) {
			if len(alias.Arguments) > 0 {
				argModule, args, ownerParams = aliasModule, alias.Arguments, nil
			}
		})
		if iface == nil || entered[iface] || conflict != "" {
			return
		}
		params := make([]string, len(iface.Generics))
		for i, generic := range iface.Generics {
			params[i] = generic.Name.Value
		}
		check, shown := make([]string, len(args)), make([]string, len(args))
		for i, arg := range args {
			check[i], shown[i] = resolve(argModule, arg).String(), arg.String()
		}
		bound := outer.Bind(params, check, shown, ownerParams)
		use := declModule + "." + iface.Name.Value + "<" + bound.Key(params)
		if visited[use] {
			return
		}
		visited[use], entered[iface] = true, true
		defer delete(entered, iface)
		for _, field := range iface.Fields {
			if field == nil || field.Name == nil || field.Type == nil {
				continue
			}
			key := strings.ToLower(field.Name.Value)
			if own[key] {
				continue
			}
			typ, changed := runtime.BindTypeRef(field.Type, bound.Shown)
			checked, _ := runtime.BindTypeRef(resolve(declModule, field.Type), bound.Check)
			source := runtime.InterfaceFieldSource{Interface: iface.Name.Value, Type: typ.String(), Check: checked.String(), Bound: changed}
			if prev, seen := sources[key]; seen {
				crossed := modules[key] != "" || declModule != ""
				if crossed && !prev.Agrees(source) {
					conflict = fmt.Sprintf("class %s inherits field %s from %s (%s) and %s (%s) with conflicting types", class.Name.Value, field.Name.Value, prev.Interface, prev.Type, source.Interface, source.Type)
					return
				}
				continue
			}
			sources[key], modules[key] = source, declModule
		}
		for _, parent := range iface.Parents {
			walk(declModule, parent, params, bound, depth+1)
		}
	}
	for _, ref := range class.Implements {
		walk("", ref, nil, runtime.InterfaceArguments{}, 0)
	}
	return conflict
}

// typeResolver spells a type written in module with its aliases followed and its names qualified.
func (r *linkKindResolver) typeResolver() func(module string, ref *ast.TypeRef) *ast.TypeRef {
	aliases := typealias.NewSourceLookup(func(module string) (*ast.Program, bool) {
		program := r.program(module)
		return program, program != nil
	})
	canonical := map[string]func(*ast.TypeRef) *ast.TypeRef{}
	return func(module string, ref *ast.TypeRef) *ast.TypeRef {
		if canonical[module] == nil {
			canonical[module] = typealias.Canonicalizer(r.program(module), module)
		}
		return typealias.Expand(canonical[module](ref), aliases.Target)
	}
}

// interfaceDecl resolves name as seen from module to its interface declaration and declaring module.
func (r *linkKindResolver) interfaceDecl(module, name string, depth int) (*ast.InterfaceStatement, string) {
	return r.interfaceDeclVia(module, name, depth, func(string, *ast.TypeRef) {})
}

// interfaceDeclVia is interfaceDecl telling through each alias target on the way and the module that declares it.
func (r *linkKindResolver) interfaceDeclVia(module, name string, depth int, through func(module string, target *ast.TypeRef)) (*ast.InterfaceStatement, string) {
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
				return r.interfaceDeclVia(strings.Join(imp.Path, "."), member, depth+1, through)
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
				through(module, s.Type)
				return r.interfaceDeclVia(module, s.Type.Name, depth+1, through)
			}
		case *ast.FromImportStatement:
			for _, item := range s.Names {
				if item.Name != nil && item.Local() == name {
					return r.interfaceDeclVia(strings.Join(s.Path, "."), item.Name.Value, depth+1, through)
				}
			}
		}
	}
	return nil, ""
}
