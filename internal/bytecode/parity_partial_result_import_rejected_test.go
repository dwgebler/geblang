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

// parityModuleErrors runs mainSource with modules on both backends and returns each backend's error text.
func parityModuleErrors(t *testing.T, modules map[string]string, mainSource string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	for name, source := range modules {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	p := parser.New(lexer.New(mainSource))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	var evOut bytes.Buffer
	evErr := ""
	if _, err := evaluator.NewWithArgsAndModulePaths(&evOut, nil, []string{dir}).Eval(program); err != nil {
		evErr = err.Error()
	}
	aliases := bcloader.SourceTypeAliasLookup(program, "", []string{dir})
	chunk, err := bytecode.CompileWithOptions(program, []byte(mainSource), "parity", bytecode.CompileOptions{TypeAliasLookup: aliases})
	if err != nil {
		return evErr, err.Error()
	}
	bytecode.ResolveClassTypeAliases(&chunk, aliases)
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
	vmErr := ""
	if err := vm.Run(); err != nil {
		vmErr = err.Error()
	}
	return evErr, vmErr
}

func TestParityNamedPartialResultInImportedModuleIsRejected(t *testing.T) {
	donor := `module partial_named_donor;

func localMaybe(int a = 0): ?int { return null; }

export func inside(): string {
    int y = 2;
    try {
        y = localMaybe(a: 1);
    } catch (Error e) {
        return e.message;
    }
    return "${y}";
}
`
	main := `import io;
import partial_named_donor;

io.println(partial_named_donor.inside());
`
	want := "partial_named_donor.gb:8:13: cannot assign ?int to int y"
	ev, vm := parityModuleErrors(t, map[string]string{"partial_named_donor.gb": donor}, main)
	if !strings.Contains(ev, want) {
		t.Fatalf("evaluator error %q, want %q", ev, want)
	}
	if !strings.Contains(vm, want) {
		t.Fatalf("vm error %q, want %q", vm, want)
	}
}
