package bytecode_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"geblang/internal/bcloader"
	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

// destructorExitOutcomes reports, per backend, the exit code and the class whose sweep destructor called sys.exit.
func destructorExitOutcomes(t *testing.T, dir, source string) (string, string) {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	var evOut bytes.Buffer
	result, err := evaluator.NewWithArgsAndModulePaths(&evOut, nil, []string{dir}).Eval(program)
	if err != nil {
		t.Fatalf("evaluator: %v", err)
	}
	ev := fmt.Sprintf("%s%d %q", evOut.String(), result.ExitCode, result.ExitDestructor)
	aliases := bcloader.SourceTypeAliasLookup(program, "", []string{dir})
	chunk, err := bytecode.CompileWithOptions(program, []byte(source), "parity", bytecode.CompileOptions{TypeAliasLookup: aliases})
	if err != nil {
		t.Fatalf("compile error: %v", err)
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
	var exit bytecode.ExitError
	if err := vm.Run(); err != nil && !errors.As(err, &exit) {
		t.Fatalf("vm: %v", err)
	}
	return ev, fmt.Sprintf("%s%d %q", vmOut.String(), exit.Code, exit.Destructor)
}

func TestParityDestructorExitNamesTheClass(t *testing.T) {
	dir := t.TempDir()
	donor := "module dtorexitdonor;\nimport sys;\nexport class Remote { func ~Remote() { sys.exit(7); } }\n"
	if err := os.WriteFile(filepath.Join(dir, "dtorexitdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, source, want string }{
		{"local", "import io;\nimport sys;\nclass Res { func ~Res() { sys.exit(4); } }\nlet r = Res();\nio.println(\"body\");\n", "body\n4 \"Res\""},
		{"imported", "import dtorexitdonor;\nlet r = dtorexitdonor.Remote();\n", "7 \"Remote\""},
		{"exit zero", "import sys;\nclass Zero { func ~Zero() { sys.exit(0); } }\nlet z = Zero();\n", "0 \"Zero\""},
		{"body exit wins", "import sys;\nclass Res { func ~Res() { sys.exit(4); } }\nlet r = Res();\nsys.exit(2);\n", "2 \"\""},
		{"no exit", "class Quiet { func ~Quiet() {} }\nlet q = Quiet();\n", "0 \"\""},
	}
	for _, c := range cases {
		ev, vm := destructorExitOutcomes(t, dir, c.source)
		if ev != c.want {
			t.Fatalf("%s: evaluator %q, want %q", c.name, ev, c.want)
		}
		if vm != c.want {
			t.Fatalf("%s: vm %q, want %q", c.name, vm, c.want)
		}
	}
}
