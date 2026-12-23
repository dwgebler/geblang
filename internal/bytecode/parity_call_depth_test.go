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

// depthLimitOutputs runs source on both backends with a small call depth limit, returning each backend's output followed by its error.
func depthLimitOutputs(t *testing.T, dir, source string, limit int) (string, string) {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	var evOut bytes.Buffer
	ev := evaluator.NewWithArgsAndModulePaths(&evOut, nil, []string{dir})
	ev.SetMaxCallDepth(limit)
	if _, err := ev.Eval(program); err != nil {
		evOut.WriteString(err.Error())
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
	vm.SetMaxCallDepth(limit)
	if err := vm.Run(); err != nil {
		vmOut.WriteString(err.Error())
	}
	return evOut.String(), vmOut.String()
}

const depthDonorModule = `module depthparitydonor;
import io;
export func descend(int n): int { defer io.println("donor defer"); return 1 + descend(n + 1); }
export func bounce(any f, int n): int { return f(n + 1); }
export class Base { func down(int n): int { return 1 + this.down(n + 1); } }
`

func TestParityCallDepthLimitAcrossCallContexts(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "depthparitydonor.gb"), []byte(depthDonorModule), 0o644); err != nil {
		t.Fatal(err)
	}
	prelude := "import io;\nimport depthparitydonor;\n"
	limit := "uncaught FatalError: maximum call depth exceeded (40)\n"
	cases := []struct{ name, body, want string }{
		{"direct", "func r(int n): int { return 1 + r(n + 1); }\nr(0);\n",
			limit + "  at r (line 3)\n  at r (line 3) [x39]\n  at <top level> (line 4)"},
		{"tail", "func r(int n): int { return r(n + 1); }\nr(0);\n",
			limit + "  at r (line 3)\n  at r (line 3) [x39]\n  at <top level> (line 4)"},
		{"mutual tail", "func a(int n): int { return b(n); }\nfunc b(int n): int { return a(n + 1); }\nio.println(a(0));\n",
			limit + "  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at b (line 4)\n  at a (line 3)\n  at <top level> (line 5)"},
		{"constructor", "class C { func C(int n) { C(n + 1); } }\nC(0);\n",
			limit + "  at C.C (line 3)\n  at C.C (line 3) [x39]\n  at <top level> (line 4)"},
		{"inherited method", "class Sub extends depthparitydonor.Base {}\nSub().down(0);\n",
			limit + "  at Base.down (depthparitydonor.gb:5)\n  at Base.down (depthparitydonor.gb:5) [x39]\n  at <top level> (line 4)"},
		{"dunder", "class S { func __string(): string { return \"${this}\"; } }\nio.println(\"${S()}\");\n",
			limit + "  at S.__string (line 3)\n  at S.__string (line 3) [x39]\n  at <top level> (line 4)"},
		{"cross-module", "depthparitydonor.descend(0);\n",
			limit + "  at descend (depthparitydonor.gb:3)\n  at descend (depthparitydonor.gb:3) [x39]\n  at <top level> (line 3)"},
		{"fatal skips catch, finally and defers", "func r(int n): int { defer io.println(\"defer\"); return 1 + r(n + 1); }\n" +
			"try { r(0); } catch (any e) { io.println(\"caught\"); } finally { io.println(\"finally\"); }\n",
			limit + "  at r (line 3)\n  at r (line 3) [x39]\n  at <top level> (line 4)"},
		{"below the limit", "func r(int n): int { if (n == 0) { return 0; } return r(n - 1); }\nio.println(r(38));\n", "0\n"},
	}
	for _, c := range cases {
		ev, vm := depthLimitOutputs(t, dir, prelude+c.body, 40)
		if ev != c.want {
			t.Fatalf("%s: evaluator output %q, want %q", c.name, ev, c.want)
		}
		if vm != c.want {
			t.Fatalf("%s: vm output %q, want %q", c.name, vm, c.want)
		}
	}
}

func TestParityFatalErrorSkipsCleanup(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "depthparitydonor.gb"), []byte(depthDonorModule), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := depthLimitOutputs(t, dir, `import io;
class Res {
    func __enter(): Res { io.println("enter"); return this; }
    func __exit(): void { io.println("exit"); }
}
func steps(): generator<int> {
    defer io.println("generator defer");
    try { yield 1; yield 2; } finally { io.println("generator finally"); }
}
func inner(): void {
    defer io.println("inner defer");
    with (r = Res()) {
        for (x in steps()) {
            try {
                throw ValueError("first");
            } catch (ValueError e) {
                throw FatalError("from catch");
            } finally {
                io.println("inner finally");
            }
        }
    }
}
defer io.println("top defer");
try { inner(); } catch (any e) { io.println("caught"); } finally { io.println("outer finally"); }
`, 10000)
	want := "enter\nuncaught FatalError: from catch\n  at inner (line 17)\n  at <top level> (line 25)"
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output %q, want %q", vm, want)
	}
}
