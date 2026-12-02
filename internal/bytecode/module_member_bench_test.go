package bytecode_test

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const benchMemberDonor = `module benchdonor;
export int total = 1;
export const int LIMIT = 2;
export func one(): int { return 1; }
`

func benchModuleProgram(b *testing.B, mainSource string) {
	b.Helper()
	dir := b.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "benchdonor.gb"), []byte(benchMemberDonor), 0o644); err != nil {
		b.Fatal(err)
	}
	p := parser.New(lexer.New(mainSource))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		b.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(mainSource), "bench")
	if err != nil {
		b.Fatalf("compile: %v", err)
	}
	b.ResetTimer()
	for range b.N {
		stateful := evaluator.NewWithArgsAndModulePaths(io.Discard, nil, []string{dir})
		loader := newHarnessLoader(io.Discard, stateful)
		loader.SetModulePaths([]string{dir})
		loader.SetMainChunk(chunk)
		vm := bytecode.NewVMWithModuleLoader(chunk, io.Discard, loader)
		loader.SetMainVM(vm)
		vm.SetModulePaths([]string{dir})
		vm.SetStatefulNativeCaller(stateful)
		if err := vm.Run(); err != nil {
			b.Fatalf("vm: %v", err)
		}
	}
}

// BenchmarkModuleVariableRead reads an exported variable through the module.
func BenchmarkModuleVariableRead(b *testing.B) {
	benchModuleProgram(b, `import benchdonor;
int sum = 0;
for (int i = 0; i < 100000; i++) {
    sum = sum + benchdonor.total;
}
`)
}

// BenchmarkModuleConstRead reads an exported const through the module.
func BenchmarkModuleConstRead(b *testing.B) {
	benchModuleProgram(b, `import benchdonor;
int sum = 0;
for (int i = 0; i < 100000; i++) {
    sum = sum + benchdonor.LIMIT;
}
`)
}

// BenchmarkFromImportedVariableRead reads a from-imported exported variable.
func BenchmarkFromImportedVariableRead(b *testing.B) {
	benchModuleProgram(b, `from benchdonor import total;
int sum = 0;
for (int i = 0; i < 100000; i++) {
    sum = sum + total;
}
`)
}

// BenchmarkModuleFunctionCall calls an exported function through the module.
func BenchmarkModuleFunctionCall(b *testing.B) {
	benchModuleProgram(b, `import benchdonor;
int sum = 0;
for (int i = 0; i < 100000; i++) {
    sum = sum + benchdonor.one();
}
`)
}
