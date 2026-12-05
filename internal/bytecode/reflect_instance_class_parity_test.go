package bytecode_test

import "testing"

func TestParityReflectInstancesAnswerForTheirClass(t *testing.T) {
	donor := `module ricdonor;
import reflect;
export interface Tagged { }
export class LibBase {
    static func baseMake(): int { return 5; }
}
/** A library widget. */
export class LibWidget extends LibBase implements Tagged {
    int size = 1;
    func LibWidget(int size) { this.size = size; }
    func area(): int { return this.size; }
    static func make(): LibWidget { return LibWidget(2); }
}
export func probe(any v): list<any> {
    return [reflect.constructors(v), reflect.staticMethod(v, "make"), reflect.doc(v), reflect.location(v) == null];
}
`
	main := `import io;
import reflect;
import ricdonor;
class Base {
    static func baseMake(): int { return 1; }
}
/** Local widget. */
@immutable
class Widget extends Base {
    int n = 0;
    func Widget(int n) { this.n = n; }
    static func make(): Widget { return Widget(1); }
}
/** Local sub. */
class LocalSub extends ricdonor.LibWidget {
    func LocalSub() { parent(9); }
}
/** A box. */
class Box<T> {
    T v;
    func Box(T v) { this.v = v; }
}
func row(any v): list<any> {
    return [reflect.className(v), reflect.parent(v), reflect.methods(v), reflect.staticMethods(v), reflect.interfaces(v), reflect.constructors(v), reflect.staticMethod(v, "make"), reflect.staticMethod(v, "baseMake"), reflect.doc(v), reflect.docs(v) == null, reflect.location(v) == null];
}
func attempt(any f): string {
    try {
        f();
        return "ok";
    } catch (Error e) {
        return e.message;
    }
}
io.println(row(Widget(3)));
io.println(row(ricdonor.LibWidget(3)));
io.println(row(LocalSub()));
io.println(row(Box<int>(1)));
io.println(["${reflect.constructors(Widget)}" == "${reflect.constructors(Widget(3))}", reflect.staticMethod(Widget(3), "make") == Widget.make, reflect.staticMethod(LocalSub(), "make") == ricdonor.LibWidget.make]);
io.println(["${reflect.location(ricdonor.LibWidget)}" == "${reflect.location(ricdonor.LibWidget(3))}", "${reflect.location(Widget)}" == "${reflect.location(Widget(3))}"]);
io.println(ricdonor.probe(Widget(3)));
io.println(ricdonor.probe(LocalSub()));
io.println(ricdonor.probe(ricdonor.LibWidget(3)));
io.println((reflect.method(ricdonor.LibWidget(4), "area") as any)());
io.println(attempt(() => reflect.decorators(Widget(3))));
io.println(attempt(() => reflect.isBuiltin(Widget(3))));
io.println(attempt(() => reflect.constructors(42)));
io.println(attempt(() => reflect.constructors(null)));
io.println(attempt(() => reflect.staticMethod("x", "y")));
io.println(attempt(() => reflect.method(42, "y")));
io.println(attempt(() => reflect.doc("x")));
io.println(attempt(() => reflect.docs([1])));
`
	want := "[\"Widget\", \"Base\", [], [\"make\"], [], [[{\"class\": null, \"elementClass\": null, \"hasDefault\": false, \"name\": \"n\", \"type\": \"int\", \"valueClass\": null, \"variadic\": false}]], <func make>, <func baseMake>, \"Local widget.\", false, false]\n" +
		"[\"LibWidget\", \"LibBase\", [\"area\"], [\"make\"], [\"Tagged\"], [[{\"class\": null, \"elementClass\": null, \"hasDefault\": false, \"name\": \"size\", \"type\": \"int\", \"valueClass\": null, \"variadic\": false}]], <func make>, <func baseMake>, \"A library widget.\", false, false]\n" +
		"[\"LocalSub\", \"LibWidget\", [], [], [], [[]], <func make>, <func baseMake>, \"Local sub.\", false, false]\n" +
		"[\"Box\", null, [], [], [], [[{\"class\": null, \"elementClass\": null, \"hasDefault\": false, \"name\": \"v\", \"type\": \"T\", \"valueClass\": null, \"variadic\": false}]], null, null, \"A box.\", false, false]\n" +
		"[true, true, true]\n" +
		"[true, true]\n" +
		"[[[{\"class\": null, \"elementClass\": null, \"hasDefault\": false, \"name\": \"n\", \"type\": \"int\", \"valueClass\": null, \"variadic\": false}]], <func make>, \"Local widget.\", false]\n" +
		"[[[]], <func make>, \"Local sub.\", false]\n" +
		"[[[{\"class\": null, \"elementClass\": null, \"hasDefault\": false, \"name\": \"size\", \"type\": \"int\", \"valueClass\": null, \"variadic\": false}]], <func make>, \"A library widget.\", false]\n" +
		"4\n" +
		"reflect.decorators expects function or class, got Widget\n" +
		"reflect.isBuiltin expects class, got Widget\n" +
		"reflect.constructors expects class or instance, got int\n" +
		"reflect.constructors expects class or instance, got null\n" +
		"reflect.staticMethod expects class or instance, got string\n" +
		"reflect.method expects class or instance, got int\n" +
		"reflect.doc expects function, method, class, or interface, got string\n" +
		"reflect.docs expects function, method, class, or interface, got list\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"ricdonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
