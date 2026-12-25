package bytecode_test

import "testing"

func TestEntryScriptObjects_UsedInAModule_KeepEveryOverloadAndTheirOwnClass(t *testing.T) {
	lib := `module lib;
import async; import reflect;
export class Base { func handle(any a): any { return "module's"; } }
export class Kid extends Base { func other(): any { return 1; } }
export func value(any x): any { let h = x.handle; return h(1, 2); }
export func named(any x): any { let h = x.handle; return h(b: 2, a: 1); }
export func reflected(any x): any { return reflect.method(x, "handle")(1, 2); }
export func called(any x): any { return async.call(x.handle, 1, 2); }
export func methods(any c): any { return reflect.methods(c); }
export func parentMethods(any c): any { return reflect.methods(reflect.parentClass(c)); }
`
	source := `import io; import lib;
class Base {
    func handle(any a): any { return "one"; }
    func handle(any a, any b): any { return "two ${a} ${b}"; }
    func mine(): int { return 1; }
}
class Kid extends Base { func own(): int { return 2; } }
for (o in [Base(), Kid()]) {
    io.println("${lib.value(o)}, ${lib.named(o)}, ${lib.reflected(o)}, ${lib.called(o)}");
}
io.println(lib.methods(Kid));
io.println(lib.parentMethods(Kid));
`
	want := "two 1 2, two 1 2, two 1 2, two 1 2\ntwo 1 2, two 1 2, two 1 2, two 1 2\n[\"own\"]\n[\"handle\", \"mine\"]\n"

	ev, vm := parityModuleOutputs(t, map[string]string{"lib.gb": lib}, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestAsyncCall_CallableObject_RunsItsInvokeMethodOnTheCallersTask(t *testing.T) {
	lib := `module lib;
import async;
export func call(any o): any { return async.call(o, 1); }
`
	source := `import async; import io; import lib; import sys;
class Work { async func __invoke(int a, int b = 2): string { return "${a} ${b} ${sys.goroutineId()}"; } }
class Sub extends Work {}
class Plain { func __invoke(int a): int { return a; } }
class Not {}
int me = sys.goroutineId();
for (o in [Work(), Sub()]) {
    io.println([async.call(o, 1) == "1 2 ${me}", async.call(o, a: 1, b: 5) == "1 5 ${me}", lib.call(o) == "1 2 ${me}"]);
}
io.println(async.call(Plain(), 4));
try { async.call(Not()); } catch (Error e) { io.println(e.message); }
`
	want := "[true, true, true]\n[true, true, true]\n4\nasync.call expects a function, got Not\n"

	ev, vm := parityModuleOutputs(t, map[string]string{"lib.gb": lib}, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}
