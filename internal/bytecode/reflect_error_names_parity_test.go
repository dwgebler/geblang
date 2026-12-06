package bytecode_test

import "testing"

func TestReflectErrors_NameTheArgumentKindOnBothBackends(t *testing.T) {
	source := `import io;
import reflect;
class Box<T> {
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
show(() => reflect.typeBindings(Box));
show(() => reflect.typeBindings(fn));
show(() => reflect.typeBindings(Box.s));
show(() => reflect.typeBindings(Box().m));
show(() => reflect.parameters(Box));
show(() => reflect.returnType(Box));
show(() => reflect.returnClass(Box));
show(() => reflect.fields(fn));
show(() => reflect.methods(fn));
show(() => reflect.parent(fn));
io.println(reflect.typeBindings(Box<int>()));
`
	ev, vm := parityOutputsStdlib(t, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "reflect.typeBindings expects instance or generic collection, got class\n" +
		"reflect.typeBindings expects instance or generic collection, got func\n" +
		"reflect.typeBindings expects instance or generic collection, got func\n" +
		"reflect.typeBindings expects instance or generic collection, got func\n" +
		"reflect.parameters expects function or method, got class\n" +
		"reflect.returnType expects function or method, got class\n" +
		"reflect.returnClass expects function or method, got class\n" +
		"reflect.fields expects class, got func\n" +
		"reflect.methods expects class, got func\n" +
		"reflect.parent expects class, got func\n" +
		"{\"T\": \"int\"}\n"
	if vm != want {
		t.Fatalf("got:\n%s\nwant:\n%s", vm, want)
	}
}
