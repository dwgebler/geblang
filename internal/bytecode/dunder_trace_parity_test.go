package bytecode_test

import (
	"strings"
	"testing"
)

const dunderTraceShow = `func show(string label, callable f): void {
    try { f(); } catch (Error e) {
        let names = [];
        for (fr in errors.frames(e)) { names.push("${fr["function"]}:${fr["line"]}"); }
        io.println("${label}: ${typeof(e)} ${e.message} ${names}");
    }
}
`

func TestDunderFaultsKeepCallerFramesParity(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import errors;
import json;
`+dunderTraceShow+`class B {
    func __string(): string { any v = 5; return v; }
}
class Op {
    func __lt(any o): bool { any z = 0; return (1 / z) > 0; }
    func __index(any k): any { any z = 0; return 1 / z; }
    func __iter(): any { any z = 0; let q = 1 / z; return this; }
    func __serialize(): any { any z = 0; return 1 / z; }
}
class N {
    func __next(): any { any z = 0; return 1 / z; }
    func __done(): bool { return false; }
}
func interp(): any { return "${B()}"; }
func cast(): any { return B() as string; }
func printIt(): void { io.println(B()); }
func deferPrint(): void { defer io.println(B()); }
func sortIt(): any { return [Op(), Op()].sort(); }
func idx(): any { return Op()[1]; }
func iter(): void { for (x in Op()) { } }
func next(): void { for (x in N()) { } }
func toJson(): any { return json.stringify({"k": [Op()]}); }
show("interp", interp);
show("cast", cast);
show("print", printIt);
show("defer", deferPrint);
show("sort", sortIt);
show("index", idx);
show("iter", iter);
show("next", next);
show("json", toJson);
`)
	if ev != vm {
		t.Fatalf("dunder traces diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	for _, want := range []string{
		`interp: TypeError B.__string expects string return, got int ["B.__string:12", "interp:24", "show:5", "<top level>:33"]`,
		`cast: TypeError B.__string expects string return, got int ["B.__string:12", "cast:25", "show:5", "<top level>:34"]`,
		`print: TypeError B.__string expects string return, got int ["B.__string:12", "printIt:26", "show:5", "<top level>:35"]`,
		`defer: TypeError B.__string expects string return, got int ["B.__string:12", "deferPrint:27", "show:5", "<top level>:36"]`,
		`sort: RuntimeError decimal division by zero ["Op.__lt:15", "sortIt:28", "show:5", "<top level>:37"]`,
		`index: RuntimeError decimal division by zero ["Op.__index:16", "idx:29", "show:5", "<top level>:38"]`,
		`iter: RuntimeError decimal division by zero ["Op.__iter:17", "iter:30", "show:5", "<top level>:39"]`,
		`next: RuntimeError decimal division by zero ["N.__next:21", "next:31", "show:5", "<top level>:40"]`,
		`json: RuntimeError decimal division by zero ["Op.__serialize:18", "toJson:32", "show:5", "<top level>:41"]`,
	} {
		if !strings.Contains(vm, want+"\n") {
			t.Fatalf("missing %q in:\n%s", want, vm)
		}
	}
}

func TestImportedDunderFaultsKeepCallerFramesParity(t *testing.T) {
	donor := `module dunderdonor;
export class R {
    func __string(): string { any v = 5; return v; }
    func __lt(any o): bool { any z = 0; return (1 / z) > 0; }
    func __index(any k): any { any z = 0; return 1 / z; }
    func __iter(): any { any z = 0; let q = 1 / z; return this; }
}
`
	main := `import io;
import errors;
import dunderdonor;
` + dunderTraceShow + `class Kid extends dunderdonor.R {}
func interp(): any { return "${dunderdonor.R()}"; }
func sortIt(): any { return [dunderdonor.R(), dunderdonor.R()].sort(); }
func idx(): any { return dunderdonor.R()[1]; }
func iter(): void { for (x in dunderdonor.R()) { } }
func kid(): any { return "${Kid()}"; }
show("interp", interp);
show("sort", sortIt);
show("index", idx);
show("iter", iter);
show("kid", kid);
`
	ev, vm := parityModuleOutputs(t, map[string]string{"dunderdonor.gb": donor}, main)
	if ev != vm {
		t.Fatalf("imported dunder traces diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	for _, want := range []string{
		`interp: TypeError R.__string expects string return, got int ["R.__string:3", "interp:12", "show:5", "<top level>:17"]`,
		`sort: RuntimeError decimal division by zero ["R.__lt:4", "sortIt:13", "show:5", "<top level>:18"]`,
		`index: RuntimeError decimal division by zero ["R.__index:5", "idx:14", "show:5", "<top level>:19"]`,
		`iter: RuntimeError decimal division by zero ["R.__iter:6", "iter:15", "show:5", "<top level>:20"]`,
	} {
		if !strings.Contains(vm, want+"\n") {
			t.Fatalf("missing %q in:\n%s", want, vm)
		}
	}
	if !strings.Contains(vm, `"kid:16", "show:5", "<top level>:21"]`) {
		t.Fatalf("inherited dunder lost its callers:\n%s", vm)
	}
}

func TestDunderFaultsUncaughtParity(t *testing.T) {
	source := `class B {
    func __string(): string { any v = 5; return v; }
}
func run(): string {
    return "${B()}";
}
run();
`
	ev, vm := uncaughtOnBothBackends(t, source)
	if ev != vm {
		t.Fatalf("uncaught render diverges\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "  at B.__string (line 2)\n  at run (line 5)\n  at <top level> (line 7)"
	if !strings.HasSuffix(vm, want) {
		t.Fatalf("render:\n%s\nwant suffix:\n%s", vm, want)
	}
}
