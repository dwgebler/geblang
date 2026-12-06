package evaluator

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/runtime"
)

// qualifyMismatch rewrites the declared text and got texts, module-qualifying a type name the two sides share but declare apart.
func qualifyMismatch(declared *ast.TypeRef, text string, value runtime.Value, got ...string) (string, []string) {
	modules := map[string]string{}
	collectTypeRefModules(declared, modules)
	return runtime.QualifyAmbiguousTypeNames(text, func(written string) (string, bool) {
		if module, ok := modules[strings.ToLower(written)]; ok {
			return module, true
		}
		_, bare := runtime.SplitCanonicalTypeName(written)
		module, ok := modules[strings.ToLower(bare)]
		return module, ok
	}, value, got)
}

func collectTypeRefModules(ref *ast.TypeRef, modules map[string]string) {
	if ref == nil {
		return
	}
	collectTypeRefModules(ref.Left, modules)
	collectTypeRefModules(ref.Right, modules)
	if ref.CanonicalName != "" {
		module, _ := runtime.SplitCanonicalTypeName(ref.CanonicalName)
		_, bare := runtime.SplitCanonicalTypeName(ref.Name)
		modules[strings.ToLower(ref.Name)] = module
		if _, taken := modules[strings.ToLower(bare)]; !taken {
			modules[strings.ToLower(bare)] = module
		}
	}
	for _, arg := range ref.Arguments {
		collectTypeRefModules(arg, modules)
	}
}
