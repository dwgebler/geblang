package bytecode_test

import (
	"bytes"
	"strings"
	"testing"

	"geblang/internal/bcloader"
	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func loadFailureOutputs(t *testing.T, dir, source string) (evOut, evErr, vmOut, vmErr string) {
	t.Helper()
	program := parser.New(lexer.New(source)).ParseProgram()
	var ev bytes.Buffer
	if _, err := evaluator.NewWithArgsAndModulePaths(&ev, nil, []string{dir}).Eval(program); err != nil {
		evErr = err.Error()
	}
	program = parser.New(lexer.New(source)).ParseProgram()
	aliases := bcloader.SourceTypeAliasLookup(program, "", []string{dir})
	chunk, err := bytecode.CompileWithOptions(program, []byte(source), "parity", bytecode.CompileOptions{TypeAliasLookup: aliases})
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
	vm.SetModulePaths([]string{dir})
	vm.SetStatefulNativeCaller(stateful)
	stateful.SetMethodDispatcher(vm)
	if err := vm.Run(); err != nil {
		vmErr = err.Error()
	}
	return ev.String(), evErr, out.String(), vmErr
}

func TestParityImportLoadFailureRunsNothingFirst(t *testing.T) {
	dir := writeParityModules(t, map[string]string{
		"lof_thrower.gb": `module lof_thrower;
init {
    throw Error("boom at load");
}
export func f(): int { return 1; }
`,
		"lof_middle.gb": `module lof_middle;
import io;
init {
    io.println("middle init");
}
from lof_thrower import f;
export func g(): int { return f(); }
`,
	})
	for _, source := range []string{
		"import io;\nio.println(\"before\");\nimport lof_thrower;\nio.println(\"after\");\n",
		"import io;\nio.println(\"before\");\nfrom lof_thrower import f;\n",
		"import io;\nio.println(\"before\");\nimport lof_middle;\n",
	} {
		evOut, evErr, vmOut, vmErr := loadFailureOutputs(t, dir, source)
		if evOut != "" || vmOut != "" {
			t.Fatalf("output before load failure: evaluator %q, vm %q\n%s", evOut, vmOut, source)
		}
		if !strings.Contains(evErr, "boom at load") || !strings.Contains(vmErr, "boom at load") {
			t.Fatalf("want load failure on both: evaluator %q, vm %q", evErr, vmErr)
		}
	}
}

func TestParityImportsLoadBeforeModuleBody(t *testing.T) {
	dir := writeParityModules(t, map[string]string{
		"lob_log.gb": `module lob_log;
list<string> entries = [];
export func record(string entry): void { entries.push(entry); }
export func seen(): list<string> { return entries.copy(); }
`,
		"lob_child.gb": `module lob_child;
import lob_log;
init {
    lob_log.record("child init");
}
import lob_grandchild;
export func ping(): string { return lob_grandchild.name(); }
`,
		"lob_grandchild.gb": `module lob_grandchild;
import lob_log;
init {
    lob_log.record("grandchild init");
}
export func name(): string { return "grandchild"; }
`,
		"lob_from.gb": `module lob_from;
import lob_log;
init {
    lob_log.record("from init");
}
export func tag(): string { return "tagged"; }
`,
	})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import lob_log;
lob_log.record("main top");
import lob_child;
lob_log.record("main middle");
from lob_from import tag;
io.println(lob_log.seen());
io.println(lob_child.ping() + " " + tag());
`)
	want := `["grandchild init", "child init", "from init", "main top", "main middle"]` + "\ngrandchild tagged\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
