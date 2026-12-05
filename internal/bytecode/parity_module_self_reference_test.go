package bytecode_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/bcloader"
	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

// selfReferenceErrors runs source with modules under dir on both backends and returns each run's error text.
func selfReferenceErrors(t *testing.T, dir, source string) (string, string) {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	var evOut bytes.Buffer
	_, evErr := evaluator.NewWithArgsAndModulePaths(&evOut, nil, []string{dir}).Eval(program)
	aliases := bcloader.SourceTypeAliasLookup(program, "", []string{dir})
	chunk, err := bytecode.CompileWithOptions(program, []byte(source), "parity", bytecode.CompileOptions{TypeAliasLookup: aliases})
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	var vmOut bytes.Buffer
	stateful := evaluator.NewWithArgsAndModulePaths(&vmOut, nil, []string{dir})
	loader := newHarnessLoader(&vmOut, stateful)
	loader.SetModulePaths([]string{dir})
	loader.SetMainChunk(chunk)
	vm := bytecode.NewVMWithModuleLoader(chunk, &vmOut, loader)
	loader.SetMainVM(vm)
	vm.SetModulePaths([]string{dir})
	vm.SetStatefulNativeCaller(stateful)
	stateful.SetMethodDispatcher(vm)
	vmErr := vm.Run()
	if evErr == nil || vmErr == nil {
		t.Fatalf("want errors on both backends, got evaluator %v, vm %v", evErr, vmErr)
	}
	return evErr.Error(), vmErr.Error()
}

func TestParityModuleSelfReferenceError(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"call":      "export func run(): int { return selfref.bail(); }\n",
		"value":     "export func run(): int { let f = selfref.bail; return f(); }\n",
		"increment": "export func run(): int { selfref++; return 0; }\n",
	}
	const want = "selfref.gb:3:"
	const message = "module selfref cannot refer to itself by name; call its own functions directly"
	for name, body := range cases {
		source := "module selfref;\nexport func bail(): int { return 1; }\n" + body
		if err := os.WriteFile(filepath.Join(dir, "selfref.gb"), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
		ev, vm := selfReferenceErrors(t, dir, "import io;\nimport selfref;\nio.println(selfref.run());\n")
		if ev != vm {
			t.Fatalf("%s: evaluator %q, vm %q", name, ev, vm)
		}
		if !strings.Contains(vm, want) || !strings.Contains(vm, message) {
			t.Fatalf("%s: got %q, want %q at %q", name, vm, message, want)
		}
	}
}
