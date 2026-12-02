package bytecode_test

import "testing"

const reflectMethodCallableBody = `func describe(any r): string {
    let names = reflect.parameters(r).map(func(any p): string { return p["name"]; });
    return "${r} ${typeof(r)} ${r instanceof callable} ${reflect.doc(r)} ${names}";
}
`

func TestParityReflectMethodIsAFunction(t *testing.T) {
	source := `import io;
import reflect;
interface Greeter {
    /** greets */
    func greet(string who = "you"): string { return "hi " + who; }
}
class Base implements Greeter {
    /** adds */
    func add(int a, int b = 2): int { return a + b; }
}
class Child extends Base {}
` + reflectMethodCallableBody + `io.println(describe(reflect.method(Base(), "add")));
io.println(describe(reflect.method(Child(), "add")));
io.println(describe(reflect.method(Child(), "greet")));
io.println(reflect.method(Child(), "add")(1));
io.println(reflect.method(Child(), "add")(a: 1, b: 5));
io.println(reflect.method(Base(), "greet")(who: "x"));
`
	ev, vm := parityOutputs(t, source)
	want := "<func add> func true adds [\"a\", \"b\"]\n<func add> func true adds [\"a\", \"b\"]\n<func greet> func true greets [\"who\"]\n3\n6\nhi x\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityImportedReflectMethodIsAFunction(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"rmdonor.gb": `module rmdonor;
export interface Greeter {
    /** greets */
    func greet(string who = "you"): string { return "hi " + who; }
}
export class Base implements Greeter {
    /** adds */
    func add(int a, int b = 2): int { return a + b; }
}
`})
	source := `import io;
import reflect;
import rmdonor;
class Local extends rmdonor.Base {}
class Plain implements rmdonor.Greeter {}
` + reflectMethodCallableBody + `io.println(describe(reflect.method(rmdonor.Base(), "add")));
io.println(describe(reflect.method(Local(), "add")));
io.println(describe(reflect.method(Plain(), "greet")));
io.println(reflect.method(Local(), "add")(a: 1, b: 5));
io.println(reflect.method(Plain(), "greet")(who: "x"));
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "<func add> func true adds [\"a\", \"b\"]\n<func add> func true adds [\"a\", \"b\"]\n<func greet> func true greets [\"who\"]\n6\nhi x\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
