package bytecode_test

import (
	"strings"
	"testing"
)

const caughtTraceDonor = `module tracedonor;
import io;
import errors;

func show(string label, Error e): void {
    let names = [];
    for (fr in errors.frames(e)) { names.push("${fr["function"]}:${fr["line"]}"); }
    io.println("${label}: ${names}");
}

export func f(): void {
    any z = 0;
    try { let q = 1 / z; } catch (Error e) { show("f", e); }
}

export func g(): void {
    f();
}

export func rethrow(): void {
    any z = 0;
    try { let q = 1 / z; } catch (Error e) { show("inner", e); throw e; }
}

export class C {
    func C() {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { show("ctor", e); }
    }

    func meth(): void {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { show("meth", e); }
    }

    static func st(): void {
        any z = 0;
        try { let q = 1 / z; } catch (Error e) { show("static", e); }
    }
}
`

func TestCrossModuleCaughtTraceKeepsCallersParity(t *testing.T) {
	main := `import io;
import errors;
import tracedonor;
from tracedonor import f, C;

func viaFunc(): void {
    tracedonor.f();
}

tracedonor.f();
tracedonor.g();
tracedonor.C();
tracedonor.C().meth();
tracedonor.C.st();
f();
C.st();
viaFunc();
let fv = tracedonor.f;
fv();
let done = [1].map(func(int i): bool { tracedonor.f(); return true; });
func outer(): void { tracedonor.rethrow(); }
try { outer(); } catch (Error e) { io.println("outer: ${errors.frames(e).map(func(any fr): string { return "${fr["function"]}:${fr["line"]}"; })}"); }
`
	ev, vm := parityModuleOutputs(t, map[string]string{"tracedonor.gb": caughtTraceDonor}, main)
	if ev != vm {
		t.Fatalf("caught cross-module traces diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	for _, want := range []string{
		`f: ["f:13", "<top level>:10"]`,
		`f: ["f:13", "g:17", "<top level>:11"]`,
		`ctor: ["C.C:28", "<top level>:12"]`,
		`ctor: ["C.C:28", "<top level>:13"]`,
		`meth: ["C.meth:33", "<top level>:13"]`,
		`static: ["C.st:38", "<top level>:14"]`,
		`f: ["f:13", "<top level>:15"]`,
		`static: ["C.st:38", "<top level>:16"]`,
		`f: ["f:13", "viaFunc:7", "<top level>:17"]`,
		`f: ["f:13", "<top level>:19"]`,
		`f: ["f:13", "<closure>:20", "<top level>:20"]`,
		`inner: ["rethrow:22", "outer:21", "<top level>:22"]`,
		`outer: ["rethrow:22", "outer:21", "<top level>:22"]`,
	} {
		if !strings.Contains(vm, want+"\n") {
			t.Fatalf("missing %q in:\n%s", want, vm)
		}
	}
}
