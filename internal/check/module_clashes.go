package check

import (
	"errors"

	"geblang/internal/ast"
	"geblang/internal/modules"
)

// ModuleClashes reports imports whose name an earlier import took from another file; loadedOnly skips imports inside bodies.
func ModuleClashes(file string, program *ast.Program, opts Options, loadedOnly bool) []Diagnostic {
	if opts.Resolver == nil || program == nil {
		return nil
	}
	if merged, ok := SameModuleTestProgram(file, program, opts.Resolver); ok {
		program = merged
	}
	cache := opts.ModuleCache
	if cache == nil {
		cache = NewModuleCache()
	}
	projectImports := func(imports []modules.Import) []modules.Import {
		var out []modules.Import
		for _, imp := range imports {
			if !opts.Resolver.IsReservedModuleName(imp.Module) {
				out = append(out, imp)
			}
		}
		return out
	}
	imports := func(path string) ([]modules.Import, error) {
		if path == file {
			return projectImports(modules.ImportsOf(program)), nil
		}
		entry, err := cache.entry(path)
		if err != nil || len(entry.parseErrors) > 0 {
			return nil, nil
		}
		return projectImports(cache.importsOf(path, entry)), nil
	}
	var diags []Diagnostic
	reported := map[string]bool{}
	entry := modules.EntryImporter(DeclaredModuleName(program), file, opts.Resolver.ModulePaths)
	_ = modules.NewProgram(entry).Walk(file, imports, func(step modules.Step) (bool, error) {
		if loadedOnly && step.Lazy {
			return false, nil
		}
		var clash *modules.ClashError
		if errors.As(step.Err, &clash) && !reported[step.Module] {
			reported[step.Module] = true
			at := step.FromFile
			if at != file {
				at = displayPath(absPath(at))
			}
			diags = append(diags, Diagnostic{File: at, Line: step.Token.Line, Column: step.Token.Column, Severity: SeverityError, Rule: "import", Message: clash.Error()})
		}
		return step.Err == nil, nil
	})
	return diags
}
