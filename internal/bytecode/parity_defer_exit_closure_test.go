package bytecode_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"geblang/internal/bcloader"
	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

// exitParityOutputs runs source on both backends with modules under dir importable and returns each output and exit code.
func exitParityOutputs(t *testing.T, dir, source string) (string, int, string, int) {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	var evOut bytes.Buffer
	result, err := evaluator.NewWithArgsAndModulePaths(&evOut, nil, []string{dir}).Eval(program)
	if err != nil {
		t.Fatalf("evaluator error: %v", err)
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
	vmCode := 0
	if err := vm.Run(); err != nil {
		var exit bytecode.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("vm error: %v", err)
		}
		vmCode = exit.Code
	}
	return evOut.String(), result.ExitCode, vmOut.String(), vmCode
}

const deferExitDonor = `module defer_exit_donor;
import io;
import sys;

export func bail(int n): void {
    io.println("donor bail ${n}");
    sys.exit(n);
}
`

func TestParityDeferredCallableExits(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "defer_exit_donor.gb"), []byte(deferExitDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, source, want string
		code               int
	}{
		{"closure", `import sys; import io;
func f(): void { let g = func(): void { io.println("g"); sys.exit(7); }; defer g(); defer io.println("later"); io.println("body"); }
f(); io.println("after");`, "body\nlater\ng\n", 7},
		{"immediate closure", `import sys; import io;
func f(): void { defer (func(): void { sys.exit(7); })(); io.println("body"); }
f(); io.println("after");`, "body\n", 7},
		{"bound method", `import sys; import io;
class C { func stop(): void { io.println("stop"); sys.exit(8); } }
func f(): void { let c = C(); let m = c.stop; defer m(); io.println("body"); }
f(); io.println("after");`, "body\nstop\n", 8},
		{"cross-module", `import io; import defer_exit_donor as donor;
func f(): void { let g = donor.bail; defer g(9); io.println("body"); }
f(); io.println("after");`, "body\ndonor bail 9\n", 9},
		{"decorated", `import sys; import io;
func trace(any next): any { return func(int c): void { io.println("wrap"); next(c); }; }
@trace
func stop(int c): void { sys.exit(c); }
func f(): void { defer stop(10); io.println("body"); }
f(); io.println("after");`, "body\nwrap\n", 10},
		{"constructor", `import sys; import io;
class C { func C() { defer (func(): void { io.println("ctor defer"); sys.exit(11); })(); io.println("ctor"); } }
C(); io.println("after");`, "ctor\nctor defer\n", 11},
		{"method", `import sys; import io;
class C { func run(): void { let g = func(): void { io.println("g"); sys.exit(12); }; defer g(); io.println("run"); } }
C().run(); io.println("after");`, "run\ng\n", 12},
		{"generator", `import sys; import io;
func gen(): generator<int> { let g = func(): void { io.println("g"); sys.exit(13); }; defer g(); yield 1; }
for (x in gen()) { }
io.println("after");`, "g\n", 13},
		{"async", `import sys; import io;
async func work(): int { let g = func(): void { io.println("g"); sys.exit(14); }; defer g(); return 1; }
try { await work(); } catch (RuntimeError e) { io.println(e.message); }
io.println("after");`, "g\nasync function attempted to exit with code 14\nafter\n", 0},
		{"exit while exiting", `import sys; import io;
func f(): void { defer (func(): void { io.println("d1"); sys.exit(21); })(); defer (func(): void { io.println("d2"); sys.exit(22); })(); sys.exit(20); }
f(); io.println("after");`, "d2\nd1\n", 21},
		{"nested", `import sys; import io;
func inner(): void { defer io.println("inner defer"); defer (func(): void { io.println("inner closure"); sys.exit(31); })(); }
func outer(): void { defer io.println("outer defer"); defer (func(): void { inner(); io.println("unreached"); })(); }
outer(); io.println("after");`, "inner closure\ninner defer\nouter defer\n", 31},
		{"defer inside deferred", `import sys; import io;
func f(): void { defer (func(): void { defer (func(): void { io.println("deep"); sys.exit(51); })(); io.println("mid"); })(); }
defer io.println("top");
f(); io.println("after");`, "mid\ndeep\ntop\n", 51},
		{"throw from deferred closure", `import io;
func f(): void { let g = func(): void { io.println("g"); throw ValueError("boom"); }; defer g(); }
try { f(); } catch (ValueError e) { io.println("caught ${e.message}"); }
io.println("after");`, "g\ncaught boom\nafter\n", 0},
	}
	for _, c := range cases {
		evOut, evCode, vmOut, vmCode := exitParityOutputs(t, dir, c.source)
		if evOut != c.want || evCode != c.code {
			t.Fatalf("%s evaluator: exit %d output %q, want exit %d output %q", c.name, evCode, evOut, c.code, c.want)
		}
		if vmOut != c.want || vmCode != c.code {
			t.Fatalf("%s vm: exit %d output %q, want exit %d output %q", c.name, vmCode, vmOut, c.code, c.want)
		}
	}
}
