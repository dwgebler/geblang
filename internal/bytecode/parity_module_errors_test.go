package bytecode_test

import (
	"bytes"
	"testing"

	"geblang/internal/bcloader"
	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

// parityModulesDirWithErrors is parityOutputsModulesDir returning each backend's error instead of failing.
func parityModulesDirWithErrors(t *testing.T, dir, source string) (string, string, error, error) {
	t.Helper()
	parse := func() *parser.Parser {
		return parser.New(lexer.New(source))
	}
	p := parse()
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	var evOut bytes.Buffer
	_, evErr := evaluator.NewWithArgsAndModulePaths(&evOut, nil, []string{dir}).Eval(program)
	p = parse()
	program = p.ParseProgram()
	aliases := bcloader.SourceTypeAliasLookup(program, "", []string{dir})
	chunk, vmErr := bytecode.CompileWithOptions(program, []byte(source), "parity", bytecode.CompileOptions{TypeAliasLookup: aliases})
	var vmOut bytes.Buffer
	if vmErr == nil {
		bytecode.ResolveClassTypeAliases(&chunk, aliases)
		stateful := evaluator.NewWithArgsAndModulePaths(&vmOut, nil, []string{dir})
		loader := newHarnessLoader(&vmOut, stateful)
		loader.SetModulePaths([]string{dir})
		loader.SetMainChunk(chunk)
		vm := bytecode.NewVMWithModuleLoader(chunk, &vmOut, loader)
		loader.SetMainVM(vm)
		vm.SetModulePaths([]string{dir})
		vm.SetStatefulNativeCaller(stateful)
		stateful.SetMethodDispatcher(vm)
		vmErr = vm.Run()
	}
	return evOut.String(), vmOut.String(), evErr, vmErr
}
