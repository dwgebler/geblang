package evaluator

import (
	"geblang/internal/analysis"
	"geblang/internal/ast"
	"geblang/internal/bytecode"
	"geblang/internal/modules"
	"geblang/internal/semantic"
	"geblang/internal/typealias"
)

// ModuleStaticChecker compiles an imported module the way the VM loader would, e.g. through the bytecode cache; modulePaths are the folders its imports search, its own first.
type ModuleStaticChecker func(canonical, path string, source []byte, program *ast.Program, modulePaths []string) error

// SetModuleStaticChecker replaces the in-memory compile used to check imported modules.
func (e *Evaluator) SetModuleStaticChecker(check ModuleStaticChecker) {
	e.moduleStaticChecker = check
}

// staticCheck rejects what the bytecode compiler reports as a genuine static error, so both backends refuse the same programs.
func (e *Evaluator) staticCheck(program *ast.Program) error {
	_, err := bytecode.CompileWithOptions(program, nil, "", e.staticCheckOptions(program, e.sourceModules("", program, e.program.Entry())))
	return staticError(err)
}

func (e *Evaluator) staticCheckOptions(program *ast.Program, reach analysis.Modules) bytecode.CompileOptions {
	return bytecode.CompileOptions{NativeSymbols: CachedNativeModuleSymbols(), TypeAliasLookup: analysis.TypeLookup(program, reach), ModuleNote: e.shadowNote, ClassRelations: semantic.Descent(reach.Load)}
}

// sourceModules is how program, the module named canonical or "" for the entry file, reaches the modules it imports.
func (e *Evaluator) sourceModules(canonical string, program *ast.Program, importer modules.Importer) analysis.Modules {
	resolver := importer.Resolver().FollowingFiles(program)
	load := func(module string) (*ast.Program, bool) {
		path, err := resolver.Chosen(module)
		if err != nil {
			return nil, false
		}
		return e.sourceTypeProgram(path)
	}
	return analysis.Modules{Canonical: canonical, Resolve: resolvedPath(resolver), Load: load, Aliases: typealias.NewSourceLookup(load).Target}
}

func resolvedPath(resolver *modules.Resolver) func(string) (string, bool) {
	return func(canonical string) (string, bool) {
		path, err := resolver.Resolve(canonical)
		return path, err == nil
	}
}

func (e *Evaluator) namesOtherModule(alias, module string) bool {
	return typealias.NamesOtherModule(resolvedPath(e.importer().Resolver()), nil)(alias, module)
}

func (e *Evaluator) moduleStaticCheck(canonical, path string, source []byte, program *ast.Program, module modules.Importer) error {
	if e.moduleStaticChecker == nil {
		opts := e.staticCheckOptions(program, e.sourceModules("", program, module))
		_, err := bytecode.CompileWithOptions(program, nil, "", opts)
		return bytecode.InFile(path, staticError(err))
	}
	return staticError(e.moduleStaticChecker(canonical, path, source, program, module.Paths))
}

func staticError(err error) error {
	if err == nil || bytecode.IsParityError(err) {
		return nil
	}
	return err
}
