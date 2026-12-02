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

const importWriteDonor = `module iwstore;
export class Box { int n = 0; }
export int total = 1;
export list<int> items = [1];
export dict<string, int> counts = {};
export set<int> tags = {1};
export Box box = Box();
export func size(): int { return items.length(); }
export func countOf(string k): int { return counts[k] ?? -1; }
export func hasTag(int t): bool { return tags.contains(t); }
export func boxN(): int { return box.n; }
export func swap(): void { items = [7, 8]; box = Box(); total += 10; }
`

func TestFromImportedObjectsAreTheModulesOwnParity(t *testing.T) {
	modules := map[string]string{"iwstore.gb": importWriteDonor}
	main := `import io;
import iwstore;
from iwstore import items, counts, tags, box, total, size, countOf, hasTag, boxN, swap;
from iwstore import items as held;
items.push(2);
held.push(3);
counts["a"] = 5;
tags.add(9);
box.n = 4;
io.println([size(), countOf("a"), boxN()]);
io.println([hasTag(9), iwstore.items == [1, 2, 3]]);
swap();
items.push(9);
io.println([items, held, iwstore.items, box.n, total]);
func shadow(int total): int { total += 1; return total; }
let local = func(): int { list<int> items = [5]; items = [6]; return items[0]; };
io.println([shadow(1), local(), size()]);
`
	ev, vm := parityModuleOutputs(t, modules, main)
	want := "[3, 5, 4]\n[true, true]\n[[7, 8, 9], [7, 8, 9], [7, 8, 9], 0, 11]\n[2, 6, 3]\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestWritesToFromImportedNamesRejectedParity(t *testing.T) {
	cases := map[string]string{
		"plain":    "export func f(): void { total = 2; }",
		"compound": "export func f(): void { t += 2; }",
		"postfix":  "export func f(): void { total++; }",
		"prefix":   "export func f(): void { --t; }",
		"list":     "export func f(): void { items = []; }",
		"function": "export func f(): void { size = func(): int { return 0; }; }",
		"class":    "export func f(): void { Box = null; }",
		"closure":  "export func f(): void { let g = func(): void { total = 3; }; }",
		"method":   "export class K { func m(): void { items = [1]; } }",
		"init":     "init { total = 4; }",
		"destruct": "export func f(): void { int x = 0; [total, x] = [1, 2]; }",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			writer := "module writer;\nfrom iwstore import total, items, size, Box;\nfrom iwstore import total as t;\n" + body + "\n"
			modules := map[string]string{"iwstore.gb": importWriteDonor, "writer.gb": writer}
			evErr, vmErr := importWriteErrors(t, modules, "import writer;\n")
			for label, err := range map[string]error{"evaluator": evErr, "vm": vmErr} {
				if err == nil || !strings.Contains(err.Error(), "cannot assign to imported name") {
					t.Fatalf("%s: want imported-name rejection, got %v", label, err)
				}
			}
		})
	}
}

func importWriteErrors(t *testing.T, modules map[string]string, mainSource string) (error, error) {
	t.Helper()
	dir := t.TempDir()
	for name, source := range modules {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	p := parser.New(lexer.New(mainSource))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	var evOut bytes.Buffer
	_, evErr := evaluator.NewWithArgsAndModulePaths(&evOut, nil, []string{dir}).Eval(program)
	aliases := bcloader.SourceTypeAliasLookup(program, "", []string{dir})
	chunk, err := bytecode.CompileWithOptions(program, []byte(mainSource), "parity", bytecode.CompileOptions{TypeAliasLookup: aliases})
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
	return evErr, vm.Run()
}
