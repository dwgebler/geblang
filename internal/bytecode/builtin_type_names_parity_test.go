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

func TestBuiltinTypeNameDeclarationsRejectedInImportedModules(t *testing.T) {
	for _, tc := range []struct{ donor, want string }{
		{"module donor;\nexport type any = float;\nexport func f(): int { return 1; }\n", `donor.gb:2:13: cannot use built-in type name "any" as a type alias name`},
		{"module donor;\nexport class Box<string> {}\nexport func f(): int { return 1; }\n", `donor.gb:2:18: cannot use built-in type name "string" as a type parameter name`},
		{"module donor;\nexport class set {}\nexport func f(): int { return 1; }\n", `donor.gb:2:14: cannot use built-in type name "set" as a class name`},
	} {
		t.Run(tc.want, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "donor.gb"), []byte(tc.donor), 0o644); err != nil {
				t.Fatal(err)
			}
			source := "import io;\nimport donor;\nio.println(donor.f());\n"
			p := parser.New(lexer.New(source))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatalf("parse errors: %v", p.Errors())
			}
			var evOut bytes.Buffer
			_, evErr := evaluator.NewWithArgsAndModulePaths(&evOut, nil, []string{dir}).Eval(program)
			if evErr == nil || !strings.Contains(evErr.Error(), "parse module donor: ") || !strings.Contains(evErr.Error(), tc.want) {
				t.Fatalf("evaluator error = %v, want %q", evErr, tc.want)
			}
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
			if vmErr == nil || !strings.Contains(vmErr.Error(), "parse module donor: ") || !strings.Contains(vmErr.Error(), tc.want) {
				t.Fatalf("vm error = %v, want %q", vmErr, tc.want)
			}
			if evOut.String() != "" || vmOut.String() != "" {
				t.Fatalf("module ran despite the error: eval %q, vm %q", evOut.String(), vmOut.String())
			}
		})
	}
}

func TestNamesResemblingBuiltinTypesKeepParity(t *testing.T) {
	source := `import io;
type Strings = list<string>;
class Range {
    int low;
    func Range(int low) { this.low = low; }
}
class String {
    func shout(string s): string { return s.upper(); }
}
enum Bool { Yes, No }
class Box<T> {
    T value;
    func Box(T value) { this.value = value; }
    func as<U>(): any { return this.value as U; }
}
func castTo<T>(any value): any { return value as T; }
func label(string s): string { return s + "!"; }
Strings names = ["a", "b"];
io.println(names);
io.println(Range(3).low);
io.println(String().shout("hi"));
io.println(Bool.Yes);
io.println(Box<int>(5).as<string>());
io.println(castTo<bool>(0));
io.println(castTo<string>(7));
io.println(label("ok"));
io.println(1..3 instanceof range);
`
	ev, vm := parityOutputs(t, source)
	want := "[\"a\", \"b\"]\n3\nHI\nBool.Yes\n5\nfalse\n7\nok!\ntrue\n"
	if ev != want || vm != want {
		t.Fatalf("eval %q, vm %q, want %q", ev, vm, want)
	}
}
