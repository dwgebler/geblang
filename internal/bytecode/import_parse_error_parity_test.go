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

func TestImportedModuleParseErrorNamesFileOnBothBackends(t *testing.T) {
	for _, tc := range []struct{ name, main string }{
		{"top level", "import io;\nimport donor;\nio.println(donor.f());\n"},
		{"lazy", "import io;\nfunc load(): int { import donor; return donor.f(); }\nio.println(load());\n"},
		{"caught", "import io;\nfunc load(): int { import donor; return donor.f(); }\ntry { load(); } catch (RuntimeError e) { io.println(e.message.contains(\"donor.gb:2:34: expected expression\")); }\ntry { load(); } catch (RuntimeError e) { io.println(\"again\"); }\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			donorPath := filepath.Join(dir, "donor.gb")
			if err := os.WriteFile(donorPath, []byte("module donor;\nexport func f(): int { return 1 +; }\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			want := "parse module donor: " + donorPath + ":2:34: expected expression, got ;"
			p := parser.New(lexer.New(tc.main))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatalf("parse errors: %v", p.Errors())
			}
			var evOut bytes.Buffer
			_, evErr := evaluator.NewWithArgsAndModulePaths(&evOut, nil, []string{dir}).Eval(program)
			chunk, err := bytecode.CompileWithOptions(program, []byte(tc.main), "parity", bytecode.CompileOptions{TypeAliasLookup: bcloader.SourceTypeAliasLookup(program, "", []string{dir})})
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
			if tc.name == "caught" {
				if evErr != nil || vmErr != nil || evOut.String() != "true\nagain\n" || vmOut.String() != evOut.String() {
					t.Fatalf("eval %q %v, vm %q %v", evOut.String(), evErr, vmOut.String(), vmErr)
				}
				return
			}
			if evErr == nil || !strings.Contains(evErr.Error(), want) {
				t.Fatalf("evaluator error = %v, want %q", evErr, want)
			}
			if vmErr == nil || !strings.Contains(vmErr.Error(), want) {
				t.Fatalf("vm error = %v, want %q", vmErr, want)
			}
			if evOut.String() != "" || vmOut.String() != "" {
				t.Fatalf("program ran despite the error: eval %q, vm %q", evOut.String(), vmOut.String())
			}
		})
	}
}
