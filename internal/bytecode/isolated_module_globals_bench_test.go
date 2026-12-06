package bytecode_test

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/runtime"
)

func benchmarkIsolatedHandlerModules(b *testing.B, modules int) {
	dir := b.TempDir()
	var imports, calls strings.Builder
	calls.WriteString("0")
	for i := 1; i <= modules; i++ {
		src := fmt.Sprintf(`module m%d;
let n = 0;
let config = {"name": "m%d", "limits": [1, 2, 3, 4, 5], "flags": {"a": true, "b": false}};
export func bump(): int {
    n = n + 1;
    return n;
}
`, i, i)
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("m%d.gb", i)), []byte(src), 0o644); err != nil {
			b.Fatal(err)
		}
		fmt.Fprintf(&imports, "import m%d;\n", i)
		fmt.Fprintf(&calls, " + m%d.bump()", i)
	}
	source := imports.String() + "export func handler(dict<string, any> req): int {\n    return " + calls.String() + ";\n}\n"
	program := parser.New(lexer.New(source)).ParseProgram()
	chunk, err := bytecode.Compile(program, []byte(source), "bench")
	if err != nil {
		b.Fatal(err)
	}
	stateful := evaluator.NewWithArgsAndModulePaths(io.Discard, nil, []string{dir})
	loader := newHarnessLoader(io.Discard, stateful)
	loader.SetModulePaths([]string{dir})
	loader.SetMainChunk(chunk)
	vm := bytecode.NewVMWithModuleLoader(chunk, io.Discard, loader)
	loader.SetMainVM(vm)
	vm.SetModulePaths([]string{dir})
	vm.SetStatefulNativeCaller(stateful)
	if err := vm.Run(); err != nil {
		b.Fatal(err)
	}
	exports, err := vm.Exports()
	if err != nil {
		b.Fatal(err)
	}
	handler := exports["handler"]
	args := []runtime.Value{runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil)}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := vm.CallIsolatedHandler(handler, args); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkIsolatedHandlerTouching0Modules(b *testing.B) { benchmarkIsolatedHandlerModules(b, 0) }
func BenchmarkIsolatedHandlerTouching1Module(b *testing.B)  { benchmarkIsolatedHandlerModules(b, 1) }
func BenchmarkIsolatedHandlerTouching5Modules(b *testing.B) { benchmarkIsolatedHandlerModules(b, 5) }
