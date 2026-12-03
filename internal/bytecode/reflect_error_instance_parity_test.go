package bytecode_test

import "testing"

func TestParityReflectErrorInstancesReflectTheirClass(t *testing.T) {
	donor := `module reidonor;
import reflect;
/** A library error. */
export class LibErr extends ValueError {
    func code(): int { return 1; }
}
export class LibErr2 extends LibErr { }
export func make(): any { return LibErr2("y"); }
export func probe(any v): list<any> {
    return [reflect.parent(v), reflect.parentClass(v), reflect.class(v), reflect.methods(v)];
}
`
	main := `import io;
import reflect;
import reidonor;
interface Hinted { func hint(): string; }
/** My error. */
class MyErr extends RuntimeError implements Hinted {
    int extra = 3;
    func hint(): string { return "h"; }
    static func make(): MyErr { return MyErr("m"); }
}
class MyErr2 extends MyErr { }
class Plain extends TypeError { }
func row(any v): list<any> {
    return [reflect.className(v), reflect.parent(v), reflect.parentClass(v), reflect.class(v), reflect.methods(v), reflect.fields(v, inherited: true).map((any f) => f["name"]), reflect.interfaces(v), reflect.staticMethods(v), reflect.constructors(v), reflect.method(v, "hint"), reflect.staticMethod(v, "make"), reflect.doc(v), reflect.location(v) == null];
}
io.println(row(MyErr2("x")));
io.println(row(MyErr("x")));
io.println(row(Plain("x")));
io.println(row(RuntimeError("x")));
io.println(row(reidonor.make()));
io.println(row(reidonor.LibErr("z")));
io.println([reflect.parentClass(MyErr2("x")) == MyErr, reflect.parentClass(Plain("x")) == TypeError, reflect.class(ValueError("v")) == ValueError, reflect.parentClass(ValueError("v")) == Error, reflect.parentClass(Error("e"))]);
io.println([reflect.class(reidonor.make()) == reidonor.LibErr2, reflect.parentClass(reidonor.make()) == reidonor.LibErr]);
try {
    throw MyErr2("thrown");
} catch (MyErr e) {
    io.println([reflect.parent(e), reflect.class(e) == MyErr2]);
}
io.println(reidonor.probe(MyErr2("x")));
io.println(reidonor.probe(Plain("x")));
io.println(reidonor.probe(reidonor.make()));
`
	want := "[\"MyErr2\", \"MyErr\", <class MyErr>, <class MyErr2>, [], [\"extra\"], [], [], [], <func hint>, <func make>, null, false]\n" +
		"[\"MyErr\", \"RuntimeError\", <class RuntimeError>, <class MyErr>, [\"hint\"], [\"extra\"], [\"Hinted\"], [\"make\"], [], <func hint>, <func make>, \"My error.\", false]\n" +
		"[\"Plain\", \"TypeError\", <class TypeError>, <class Plain>, [], [], [], [], [], null, null, null, false]\n" +
		"[\"RuntimeError\", \"Error\", <class Error>, <class RuntimeError>, [], [], [], [], [], null, null, null, true]\n" +
		"[\"LibErr2\", \"LibErr\", <class LibErr>, <class LibErr2>, [], [], [], [], [], null, null, null, false]\n" +
		"[\"LibErr\", \"ValueError\", <class ValueError>, <class LibErr>, [\"code\"], [], [], [], [], null, null, \"A library error.\", false]\n" +
		"[true, true, true, true, null]\n" +
		"[true, true]\n" +
		"[\"MyErr\", true]\n" +
		"[\"MyErr\", <class MyErr>, <class MyErr2>, []]\n" +
		"[\"TypeError\", <class TypeError>, <class Plain>, []]\n" +
		"[\"LibErr\", <class LibErr>, <class LibErr2>, []]\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"reidonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
