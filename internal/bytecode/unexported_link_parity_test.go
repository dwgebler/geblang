package bytecode_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"geblang/internal/bcloader"
	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const unexportedLinkDonor = `module linkvis.donor;

class Hidden {
    func name(): string { return "hidden"; }
}

interface Secret {
    func tell(): string;
}

export class Visible {
    func name(): string { return "visible"; }
}

export interface Open {
    func tell(): string;
}

export type Leak = Hidden;
export type LeakI = Secret;
export type VisibleAlias = Visible;
`

// unexportedLinkErrors runs source on both backends with dir importable and returns each backend's stdout and error text.
func unexportedLinkErrors(t *testing.T, dir, source string) (string, string) {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	var evOut bytes.Buffer
	evResult := ""
	if _, err := evaluator.NewWithArgsAndModulePaths(&evOut, nil, []string{dir}).Eval(program); err != nil {
		evResult = err.Error()
	}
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
	vmResult := ""
	if err := vm.Run(); err != nil {
		vmResult = err.Error()
	}
	return evOut.String() + evResult, vmOut.String() + vmResult
}

func TestParityRejectsLinksToUnexportedTypes(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "linkvis"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "linkvis", "donor.gb"), []byte(unexportedLinkDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	rejected := map[string]string{
		"import linkvis.donor;\nclass C extends linkvis.donor.Hidden {}\n":                                                                        `parent class "linkvis.donor.Hidden" is not declared`,
		"import linkvis.donor as d;\nclass C extends d.Hidden {}\n":                                                                               `parent class "d.Hidden" is not declared`,
		"import linkvis.donor as d;\nclass C extends d.Leak {}\n":                                                                                 `parent class "d.Leak" is not declared`,
		"import linkvis.donor as d;\ntype L = d.Hidden;\nclass C extends L {}\n":                                                                  `parent class "L" is not declared`,
		"from linkvis.donor import Leak;\nclass C extends Leak {}\n":                                                                              `parent class "Leak" is not declared`,
		"import linkvis.donor as d;\nclass C implements d.Secret { func tell(): string { return \"t\"; } }\n":                                     `interface "d.Secret" is not declared`,
		"import linkvis.donor as d;\nclass C implements d.LeakI { func tell(): string { return \"t\"; } }\n":                                      `interface "d.LeakI" is not declared`,
		"import linkvis.donor as d;\ninterface I extends d.Secret {}\n":                                                                           `parent interface "d.Secret" is not declared`,
		"import linkvis.donor as d;\nclass Base {}\nclass C extends Base implements d.Open, d.Secret { func tell(): string { return \"t\"; } }\n": `interface "d.Secret" is not declared`,
	}
	for src, want := range rejected {
		ev, vm := unexportedLinkErrors(t, dir, "import io;\n"+src+"io.println(\"LINKED\");\n")
		if !bytes.Contains([]byte(ev), []byte(want)) || bytes.Contains([]byte(ev), []byte("LINKED")) {
			t.Fatalf("%q evaluator: got %q, want %q", src, ev, want)
		}
		if !bytes.Contains([]byte(vm), []byte(want)) || bytes.Contains([]byte(vm), []byte("LINKED")) {
			t.Fatalf("%q vm: got %q, want %q", src, vm, want)
		}
	}
	accepted := `import io;
import linkvis.donor as d;

class A extends d.Visible implements d.Open {
    func tell(): string { return "told"; }
}
class B extends d.VisibleAlias {}
interface I extends d.Open {}
class Sub extends A {}

func describe(d.Hidden h): string { return "typed"; }

io.println(A().name() + " " + A().tell() + " " + B().name() + " " + Sub().tell());
io.println(describe);
`
	ev, vm := unexportedLinkErrors(t, dir, accepted)
	if ev != vm || !bytes.HasPrefix([]byte(ev), []byte("visible told visible told\n")) {
		t.Fatalf("accepted links: evaluator %q, vm %q", ev, vm)
	}
}
