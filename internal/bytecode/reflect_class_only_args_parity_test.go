package bytecode_test

import "testing"

func TestReflectClassOnlyCalls_RejectFunctionsOnBothBackends(t *testing.T) {
	source := `import io;
import reflect;
class Box {
    func m(): void {}
    static func s(): void {}
}
func fn(): void {}
func show(any f): void {
    try {
        io.println(f());
    } catch (Error e) {
        io.println(e.message);
    }
}
show(() => reflect.isBuiltin(fn));
show(() => reflect.constructors(fn));
show(() => reflect.isBuiltin(reflect.method(Box, "m")));
show(() => reflect.constructors(reflect.staticMethod(Box, "s")));
show(() => reflect.isBuiltin(Box));
show(() => reflect.constructors(Box));
`
	ev, vm := parityOutputsStdlib(t, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "reflect.isBuiltin expects class, got func\n" +
		"reflect.constructors expects class or instance, got func\n" +
		"reflect.isBuiltin expects class, got func\n" +
		"reflect.constructors expects class or instance, got func\n" +
		"false\n[]\n"
	if vm != want {
		t.Fatalf("got:\n%s\nwant:\n%s", vm, want)
	}
}
