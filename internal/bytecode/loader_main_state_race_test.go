package bytecode_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"geblang/internal/bcloader"
	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/runtime"
)

const loaderMainStateRaceDonor = `module lmsdonor;
export interface Tagged {
    func tag(): string { return "t"; }
}
`

func loaderMainStateRaceSource(classes int) string {
	var b strings.Builder
	b.WriteString("import io;\nimport lmsdonor;\n")
	b.WriteString("func deco(any c): any { return c; }\nfunc one(int i): int { return i + 1; }\n")
	for i := 0; i < classes; i++ {
		fmt.Fprintf(&b, "@deco class C%d implements lmsdonor.Tagged {}\n", i)
	}
	fmt.Fprintf(&b, "io.println(C%d().tag());\n", classes-1)
	return b.String()
}

// Run under -race: entry-module workers are checked out on another goroutine while the entry VM defines and decorates classes.
func TestLoaderEntryWorkersWhileEntryDefinesClasses(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lmsdonor.gb"), []byte(loaderMainStateRaceDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := loaderMainStateRaceSource(200)
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	aliases := bcloader.SourceTypeAliasLookup(program, "", []string{dir})
	chunk, err := bytecode.CompileWithOptions(program, []byte(source), "race", bytecode.CompileOptions{TypeAliasLookup: aliases})
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	oneIndex := int64(-1)
	for i, fn := range chunk.Functions {
		if fn.Name == "one" {
			oneIndex = int64(i)
		}
	}
	if oneIndex < 0 {
		t.Fatal("function one not found")
	}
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

	done := make(chan struct{})
	var wg sync.WaitGroup
	var callErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := int64(0); ; i++ {
			select {
			case <-done:
				return
			default:
			}
			got, err := loader.CallModuleFunction(runtime.BytecodeFunction{Index: oneIndex}, []runtime.Value{runtime.SmallInt{Value: i}}, nil)
			if err != nil {
				callErr = err
				return
			}
			if n, ok := got.(runtime.SmallInt); !ok || n.Value != i+1 {
				callErr = fmt.Errorf("one(%d) returned %v", i, got)
				return
			}
		}
	}()
	runErr := vm.Run()
	close(done)
	wg.Wait()
	if runErr != nil {
		t.Fatalf("vm error: %v", runErr)
	}
	if callErr != nil {
		t.Fatalf("worker call: %v", callErr)
	}
	if out.String() != "t\n" {
		t.Fatalf("output %q", out.String())
	}
}
