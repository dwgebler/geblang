package native

import (
	"slices"
	"sync"

	"geblang/internal/ast"
	"geblang/internal/typealias"
)

// ambientTypes is the frozen list of native types accepted without an import; http.Headers and http.Cookie values are not instances.
var ambientTypes = map[string][]string{
	"http":    {"Request", "Response", "Client", "Builder", "CookieJar", "FetchStream", "Cookie", "Headers"},
	"process": {"Process", "Result"},
	"db":      {"Connection", "Transaction", "Statement", "Rows"},
	"test":    {"Test"},
	"re":      {"Pattern", "RegexSet"},
	"pcre":    {"Pattern"},
	"net":     {"IpSet"},
	"json":    {"JsonStreamInterface"},
	"xml":     {"XmlStreamInterface"},
	"yaml":    {"YamlStreamInterface"},
	"csv":     {"CsvStreamInterface"},
	"log":     {"LogInterface"},
}

// importedClassTypes names the native classes and interfaces that need an import; new ones go here.
var importedClassTypes = map[string][]string{}

var ambientTypeOwners = func() map[string][]string {
	owners := map[string][]string{}
	for module, names := range ambientTypes {
		for _, name := range names {
			owners[name] = append(owners[name], module)
		}
	}
	return owners
}()

// IsNativeType reports whether module exports name as a type.
func IsNativeType(module, name string) bool {
	return slices.Contains(ambientTypes[module], name) || slices.Contains(importedClassTypes[module], name) || IsObjectType(module, name)
}

// IsAmbientNativeType reports whether name is a native type accepted without an import.
func IsAmbientNativeType(name string) bool { return len(ambientTypeOwners[name]) > 0 }

// AmbientTypeOwners returns every module exporting an ambient type name.
func AmbientTypeOwners() map[string][]string {
	out := make(map[string][]string, len(ambientTypeOwners))
	for name, modules := range ambientTypeOwners {
		out[name] = slices.Clone(modules)
	}
	return out
}

// AmbientTypeTarget spells an ambient name with its module, or reports false when several modules export it.
func AmbientTypeTarget(name string) (string, bool) {
	if owners := ambientTypeOwners[name]; len(owners) == 1 {
		return owners[0] + "." + name, true
	}
	return "", false
}

func init() {
	typealias.Ambient = func(program *ast.Program) typealias.Lookup { return AmbientTypesInScope(program) }
}

// AmbientTypesInScope returns the lookup for ambient names program uses without giving them another meaning.
func AmbientTypesInScope(program *ast.Program) func(name string) (string, bool) {
	names := sync.OnceValue(func() map[string]bool {
		taken := ast.UserTypeNames(program)
		ast.Inspect(program, func(node any) {
			switch n := node.(type) {
			case *ast.TypeParam:
				if n.Name != nil {
					taken[n.Name.Value] = true
				}
			case *ast.TypeAliasStatement:
				taken[n.Name.Value] = true
			}
		})
		var written map[string]bool
		ast.Inspect(program, func(node any) {
			if block, ok := node.(*ast.BlockStatement); ok {
				eachAmbientBodyImport(block, func(_ *ast.FromImportStatement, local string) {
					if written == nil {
						written = AmbientNames(program)
					}
					taken[local] = taken[local] || !written[local]
				})
			}
		})
		return taken
	})
	return func(name string) (string, bool) {
		target, ok := AmbientTypeTarget(name)
		if !ok {
			return "", false
		}
		return target, !names()[name]
	}
}
