package native

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/typealias"
)

// ScopedTypeLookup is typealias.ScopedLookup that also resolves every spelling of a native type to module.Name, which no source declares.
func ScopedTypeLookup(program *ast.Program, canonical string, targets typealias.Lookup) typealias.Lookup {
	lookup := typealias.ScopedLookup(program, canonical, targets)
	imports := map[string]string{}
	fromImports := map[string]string{}
	for _, stmt := range program.Statements {
		switch s := stmt.(type) {
		case *ast.ImportStatement:
			imports[s.ModuleName()] = strings.Join(s.Path, ".")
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
	// Written out, a module another import's alias hides would be read as that other module.
	hidden := func(module string) bool {
		path, ok := imports[module]
		return ok && path != module
	}
	return func(name string) (string, bool) {
		if target, ok := lookup(name); ok {
			return target, true
		}
		if dot := strings.LastIndexByte(name, '.'); dot > 0 {
			module, member := imports[name[:dot]], name[dot+1:]
			if module == "" || module == name[:dot] || hidden(module) || !IsNativeType(module, member) {
				return "", false
			}
			return module + "." + member, true
		}
		if target, ok := fromImports[name]; ok {
			return target, !hidden(target[:strings.LastIndexByte(target, '.')])
		}
		return ambient(name)
	}
}
