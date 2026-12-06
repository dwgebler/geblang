package evaluator

import (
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
		TypeAliasLookup: typealias.ScopedLookup(program, "", e.sourceTypeAliasTargets().Target),
		ModuleNote:      e.shadowNote,
	}
	_, err := bytecode.CompileWithOptions(program, nil, "", opts)
	return staticError(err)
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
