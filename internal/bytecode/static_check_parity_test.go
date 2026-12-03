package bytecode_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/ast"
	"geblang/internal/bcloader"
	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func parseStaticCheckProgram(t *testing.T, source string) *ast.Program {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	return program
}

func TestStaticCheck_UncalledTypeError_EvaluatorRejectsLikeVM(t *testing.T) {
	source := `import io;
func takesInt(int x): int { return x; }
func never(): void { takesInt("s"); }
io.println("ran");
`
	var evOut bytes.Buffer

	_, evErr := evaluator.New(&evOut).Eval(parseStaticCheckProgram(t, source))
	_, vmErr := bytecode.Compile(parseStaticCheckProgram(t, source), []byte(source), "parity")

	want := "line 3:22: takesInt expects int for parameter 'x', got string"
	if vmErr == nil || vmErr.Error() != want {
		t.Fatalf("vm compile error: got %v, want %q", vmErr, want)
	}
	if evErr == nil || evErr.Error() != want {
		t.Fatalf("evaluator error: got %v, want %q", evErr, want)
	}
	if evOut.Len() != 0 {
		t.Fatalf("evaluator ran the program before rejecting it: %q", evOut.String())
	}
}

func TestStaticCheck_UncalledTypeErrorInImportedModule_RejectedAtImportOnBothBackends(t *testing.T) {
	dir := t.TempDir()
	module := `module staticdonor;
export func takesInt(int x): int { return x; }
func never(): void { takesInt("s"); }
export func ok(): int { return 1; }
`
	if err := os.WriteFile(filepath.Join(dir, "staticdonor.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import staticdonor;
io.println(staticdonor.ok());
`
	var evOut bytes.Buffer

	_, evErr := evaluator.NewWithArgsAndModulePaths(&evOut, nil, []string{dir}).Eval(parseStaticCheckProgram(t, source))
	vmOut, vmErr := runModulesDirVM(t, dir, source)

	want := "module staticdonor: " + filepath.Join(dir, "staticdonor.gb") + ":3:22: takesInt expects int for parameter 'x', got string"
	if vmErr == nil || !strings.Contains(vmErr.Error(), want) {
		t.Fatalf("vm error: got %v, want it to contain %q", vmErr, want)
	}
	if evErr == nil || !strings.Contains(evErr.Error(), want) {
		t.Fatalf("evaluator error: got %v, want it to contain %q", evErr, want)
	}
	if evOut.Len() != 0 || vmOut != "" {
		t.Fatalf("output despite the failed import: evaluator %q, vm %q", evOut.String(), vmOut)
	}
}

func TestStaticCheck_CapabilityGapStillRunsOnEvaluator(t *testing.T) {
	source := `import io;
let marker = 1;
io.println(dir().contains("marker"));
`
	var evOut bytes.Buffer

	_, evErr := evaluator.New(&evOut).Eval(parseStaticCheckProgram(t, source))
	_, vmErr := bytecode.Compile(parseStaticCheckProgram(t, source), []byte(source), "parity")

	if evErr != nil || evOut.String() != "true\n" {
		t.Fatalf("evaluator: got %q, %v", evOut.String(), evErr)
	}
	if !bytecode.IsParityError(vmErr) {
		t.Fatalf("dir() on the VM: got %v, want a capability gap", vmErr)
	}
}

func TestStaticCheck_EnumInterfaceDefaultsDoNotLeakIntoEvaluatorAST(t *testing.T) {
	source := `import io;
interface Holder<T> {
    func get(): T;
    func twice(): list<T> {
        return [this.get(), this.get()];
    }
}
enum Digit implements Holder<int> {
    One;
    func get(): int { return 1; }
}
io.println(Digit.One.twice());
`

	ev, vm := parityOutputs(t, source)

	if ev != "[1, 1]\n" || vm != ev {
		t.Fatalf("evaluator %q, vm %q", ev, vm)
	}
}

// runModulesDirVM runs source on the VM with modules under dir importable, returning output and the run error.
func runModulesDirVM(t *testing.T, dir, source string) (string, error) {
	t.Helper()
	program := parseStaticCheckProgram(t, source)
	aliases := bcloader.SourceTypeAliasLookup(program, "", []string{dir})
	chunk, err := bytecode.CompileWithOptions(program, []byte(source), "parity", bytecode.CompileOptions{TypeAliasLookup: aliases})
	if err != nil {
		return "", err
	}
	bytecode.ResolveClassTypeAliases(&chunk, aliases)
	var out bytes.Buffer
	stateful := evaluator.NewWithArgsAndModulePaths(&out, nil, []string{dir})
	loader := newHarnessLoader(&out, stateful)
	loader.SetModulePaths([]string{dir})
	loader.SetMainChunk(chunk)
	vm := bytecode.NewVMWithModuleLoader(chunk, &out, loader)
	loader.SetMainVM(vm)
	vm.SetModulePaths([]string{dir})
	vm.SetStatefulNativeCaller(stateful)
	stateful.SetMethodDispatcher(vm)
	err = vm.Run()
	return out.String(), err
}
