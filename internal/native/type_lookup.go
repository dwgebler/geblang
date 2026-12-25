package native

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/typealias"
)

// ScopedTypeLookup is typealias.ScopedLookup that also resolves every spelling of a native type to module.Name, which no source declares. Call desugar.ModuleTypeNames first.
func ScopedTypeLookup(program *ast.Program, canonical string, targets typealias.Lookup) typealias.Lookup {
	lookup := typealias.ScopedLookup(program, canonical, targets)
	imports := map[string]*ast.ImportStatement{}
	fromImports := map[string]string{}
	for _, stmt := range program.Statements {
		switch s := stmt.(type) {
		case *ast.ImportStatement:
			imports[s.ModuleName()] = s
		case *ast.FromImportStatement:
			module := strings.Join(s.Path, ".")
			for _, item := range s.Names {
				if item.Name != nil && IsNativeType(module, item.Name.Value) {
					fromImports[item.Local()] = module + "." + item.Name.Value
				}
			}
		}
	}
	ambient := AmbientTypesInScope(program)
	return func(name string) (string, bool) {
		if target, ok := lookup(name); ok {
			return target, true
		}
		if dot := strings.LastIndexByte(name, '.'); dot > 0 {
			imp, member := imports[name[:dot]], name[dot+1:]
			if imp == nil || imp.TypesSpelled {
				return "", false
			}
			module := strings.Join(imp.Path, ".")
			if module == name[:dot] || !IsNativeType(module, member) {
				return "", false
			}
			return module + "." + member, true
		}
		if target, ok := fromImports[name]; ok {
			return target, true
		}
		return ambient(name)
	}
}
