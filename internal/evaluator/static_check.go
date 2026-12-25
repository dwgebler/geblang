package evaluator

import (
	"geblang/internal/analysis"
	"geblang/internal/ast"
	"geblang/internal/bytecode"
	"geblang/internal/typealias"
)

// ModuleStaticChecker compiles an imported module the way the VM loader would, e.g. through the bytecode cache.
type ModuleStaticChecker func(canonical, path string, source []byte, program *ast.Program, modulePaths []string) error

// SetModuleStaticChecker replaces the in-memory compile used to check imported modules.
func (e *Evaluator) SetModuleStaticChecker(check ModuleStaticChecker) {
	e.moduleStaticChecker = check
}

// staticCheck rejects what the bytecode compiler reports as a genuine static error, so both backends refuse the same programs.
func (e *Evaluator) staticCheck(program *ast.Program) error {
	opts := bytecode.CompileOptions{
		NativeSymbols:   CachedNativeModuleSymbols(),
		TypeAliasLookup: analysis.TypeLookup(program, e.sourceModules("")),
		ModuleNote:      e.shadowNote,
	}
	_, err := bytecode.CompileWithOptions(program, nil, "", opts)
	return staticError(err)
}

// sourceModules is how the module named canonical, or "" for the entry program, reaches the modules it imports.
func (e *Evaluator) sourceModules(canonical string) analysis.Modules {
	return analysis.Modules{Canonical: canonical, Resolve: e.sourceModulePath, Load: e.sourceTypeProgram, Aliases: typealias.NewSourceLookup(e.sourceTypeProgram).Target}
}

func (e *Evaluator) sourceModulePath(canonical string) (string, bool) {
	path, err := e.resolveModulePath(canonical)
	return path, err == nil
}

func (e *Evaluator) namesOtherModule(alias, module string) bool {
	return typealias.NamesOtherModule(e.sourceModulePath, nil)(alias, module)
}

func (e *Evaluator) moduleStaticCheck(canonical, path string, source []byte, program *ast.Program) error {
	if e.moduleStaticChecker == nil {
		return bytecode.InFile(path, e.staticCheck(program))
	}
	return staticError(e.moduleStaticChecker(canonical, path, source, program, e.modulePaths))
}

func staticError(err error) error {
	if err == nil || bytecode.IsParityError(err) {
		return nil
	}
	return err
}
