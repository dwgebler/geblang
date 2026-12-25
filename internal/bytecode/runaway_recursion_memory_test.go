package bytecode_test

import (
	"bytes"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"geblang/internal/bcloader"
	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

// vmRunAllocated runs source on the VM under a call depth limit and returns its output, followed by its error, and the bytes it allocated.
func vmRunAllocated(t *testing.T, dir, source string, limit int) (string, uint64) {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	aliases := bcloader.SourceTypeAliasLookup(program, "", []string{dir})
	chunk, err := bytecode.CompileWithOptions(program, []byte(source), "parity", bytecode.CompileOptions{TypeAliasLookup: aliases})
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	bytecode.ResolveClassTypeAliases(&chunk, aliases)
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
	vm.SetMaxCallDepth(limit)
	var before, after goruntime.MemStats
	goruntime.GC()
	goruntime.ReadMemStats(&before)
	if err := vm.Run(); err != nil {
		out.WriteString(err.Error())
	}
	goruntime.ReadMemStats(&after)
	return out.String(), after.TotalAlloc - before.TotalAlloc
}

const runawayLib = `module runawaylib;
export func gen(any f, any n): generator<any> { yield f(n); }
export async func acall(any f, any n): any { return f(n); }
`

func TestRunawayRecursion_ThroughGeneratorsAndTasks_UsesMemoryInProportionToItsDepth(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "runawaylib.gb"), []byte(runawayLib), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, source string }{
		{"generator", "func gen(any f, any n): generator<any> { yield f(n); }\nfunc go(int n): any { return gen(go, n + 1).next(); }\ngo(0);\n"},
		{"generator loop", "func g(int n): generator<int> { for (x in g(n + 1)) { yield x; } yield n; }\nfor (x in g(0)) {}\n"},
		{"async", "async func step(int n): int { return await step(n + 1); }\nawait step(0);\n"},
		{"module generator", "import runawaylib;\nfunc plain(int n): any { return go(n); }\nfunc go(int n): any { return runawaylib.gen(plain, n + 1).next(); }\ngo(0);\n"},
		{"module task", "import runawaylib;\nfunc plain(int n): any { return go(n); }\nfunc go(int n): any { return await runawaylib.acall(plain, n + 1); }\ngo(0);\n"},
	}
	for _, c := range cases {
		shallowOut, shallow := vmRunAllocated(t, dir, c.source, 1000)
		deepOut, deep := vmRunAllocated(t, dir, c.source, 2000)

		if !strings.HasPrefix(shallowOut, "uncaught FatalError: maximum call depth exceeded (1000)\n") {
			t.Fatalf("%s at 1000: got %q, want the depth limit error", c.name, shallowOut)
		}
		if !strings.HasPrefix(deepOut, "uncaught FatalError: maximum call depth exceeded (2000)\n") {
			t.Fatalf("%s at 2000: got %q, want the depth limit error", c.name, deepOut)
		}
		if deep > shallow*5/2 {
			t.Fatalf("%s: twice the depth allocated %d bytes against %d, more than 2.5 times as much", c.name, deep, shallow)
		}
	}
}

func TestRunawayRecursion_AtTheDefaultDepthLimit_EndsWithFatalErrorWithinBudget(t *testing.T) {
	const budget = 600 << 20
	cases := []struct{ name, source string }{
		{"generator", "func gen(any f, any n): generator<any> { yield f(n); }\nfunc go(int n): any { return gen(go, n + 1).next(); }\ngo(0);\n"},
		{"async", "async func step(int n): int { return await step(n + 1); }\nawait step(0);\n"},
	}
	for _, c := range cases {
		out, allocated := vmRunAllocated(t, t.TempDir(), c.source, 10000)

		if !strings.HasPrefix(out, "uncaught FatalError: maximum call depth exceeded (10000)\n") {
			t.Fatalf("%s: got %q, want the depth limit error", c.name, out)
		}
		if allocated > budget {
			t.Fatalf("%s: allocated %d bytes, budget %d", c.name, allocated, budget)
		}
	}
}

func TestTaskChain_EachTaskStartsTheNextAndReturns_KeepsNoFinishedTask(t *testing.T) {
	source := func(count string) string {
		return "import async;\nimport io;\nfrom async.channel import Channel;\nChannel<int> ended = Channel<int>(1);\nasync func tick(int i): void {\n    if (i < " + count + ") { await async.sleep(0); tick(i + 1); return; }\n    ended.send(i);\n}\ntick(0);\nio.println(ended.recv());\n"
	}

	shortOut, short := vmRunAllocated(t, t.TempDir(), source("1500"), 10000)
	longOut, long := vmRunAllocated(t, t.TempDir(), source("3000"), 10000)

	if shortOut != "1500\n" || longOut != "3000\n" {
		t.Fatalf("got %q and %q, want 1500 and 3000", shortOut, longOut)
	}
	if long > short*5/2 {
		t.Fatalf("twice the tasks allocated %d bytes against %d, more than 2.5 times as much", long, short)
	}
}
