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

func runWithImportsLoadedHook(t *testing.T, dir, source string) string {
	t.Helper()
	program := parser.New(lexer.New(source)).ParseProgram()
	aliases := bcloader.SourceTypeAliasLookup(program, "", []string{dir})
	chunk, err := bytecode.CompileWithOptions(program, []byte(source), "hook", bytecode.CompileOptions{TypeAliasLookup: aliases})
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	var out bytes.Buffer
	stateful := evaluator.NewWithArgsAndModulePaths(&out, nil, []string{dir})
	loader := newHarnessLoader(&out, stateful)
	loader.SetModulePaths([]string{dir})
	loader.SetMainChunk(chunk)
	vm := bytecode.NewVMWithModuleLoader(chunk, &out, loader)
	loader.SetMainVM(vm)
	vm.OnImportsLoaded(func() { out.WriteString("<imports loaded>\n") })
	vm.SetModulePaths([]string{dir})
	vm.SetStatefulNativeCaller(stateful)
	stateful.SetMethodDispatcher(vm)
	if err := vm.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	return out.String()
}

func TestOnImportsLoadedFiresOnceAfterLeadingImports(t *testing.T) {
	dir := writeParityModules(t, map[string]string{
		"hook_a.gb":    "module hook_a;\nimport io;\ninit { io.println(\"a loaded\"); }\nexport func a(): string { return \"a\"; }\n",
		"hook_b.gb":    "module hook_b;\nimport io;\ninit { io.println(\"b loaded\"); }\nexport func b(): string { return \"b\"; }\n",
		"hook_late.gb": "module hook_late;\nimport io;\ninit { io.println(\"late loaded\"); }\nexport func l(): string { return \"l\"; }\n",
	})
	source := "import io;\nimport hook_a;\nfunc late(): string {\n    import hook_late;\n    return hook_late.l();\n}\nio.println(\"body\");\nio.println(late());\nfrom hook_b import b;\nio.println(hook_a.a() + b());\n"
	got := runWithImportsLoadedHook(t, dir, source)
	want := "a loaded\nb loaded\n<imports loaded>\nbody\nlate loaded\nl\nab\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestOnImportsLoadedFiresAtOnceWithoutSourceImports(t *testing.T) {
	got := runWithImportsLoadedHook(t, t.TempDir(), "import io;\nio.println(\"body\");\n")
	if got != "<imports loaded>\nbody\n" {
		t.Fatalf("got %q", got)
	}
}
