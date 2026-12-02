package bytecode_test

import "testing"

const destructorDecoratorSource = `import io;
import reflect;
func note(any target, string label): any {
    io.println("deco " + label);
    return target;
}
func mk(string label): int {
    io.println("static " + label);
    return 1;
}
func traced(any dtor): any {
    io.println("deco traced");
    return () => {
        io.println("before");
        dtor();
        io.println("after");
    };
}
class Res {
    static int first = mk("first");
    string name = "r";
    /** Releases. */
    @note("dtor")
    @traced
    func ~Res() {
        io.println("bye " + this.name);
    }
    static int last = mk("last");
    @note("m")
    func m(): int { return 1; }
}
`

func TestParityDestructorDecoratorsRunInMemberOrderAndWrap(t *testing.T) {
	source := destructorDecoratorSource + `func scoped(): void {
    Res r = Res();
    del r;
}
scoped();
`
	ev, vm := parityOutputs(t, source)
	want := "static first\ndeco traced\ndeco dtor\nstatic last\ndeco m\nbefore\nbye r\nafter\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityReflectedDestructor(t *testing.T) {
	source := destructorDecoratorSource + `any d = reflect.method(Res, "~Res");
io.println("${d} ${typeof(d)} ${reflect.doc(d)} ${reflect.parameters(d).length()}");
io.println([x["name"] for x in reflect.decorators(d)]);
io.println(reflect.method(Res, "~Other"));
Res r = Res();
d(r);
reflect.method(r, "~Res")();
`
	// The exit sweep still destroys r: a reflected call does not mark it destroyed.
	ev, vm := parityOutputs(t, source)
	want := "static first\ndeco traced\ndeco dtor\nstatic last\ndeco m\n" +
		"<func ~Res> func Releases. 0\n[\"note\", \"traced\"]\nnull\n" +
		"before\nbye r\nafter\nbefore\nbye r\nafter\n" +
		"before\nbye r\nafter\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityImportedDecoratedDestructor(t *testing.T) {
	donor := "module dddonor;\nimport io;\nexport func traced(any dtor): any {\n    io.println(\"deco traced\");\n    return () => {\n        io.println(\"before\");\n        dtor();\n    };\n}\nexport class Pool {\n    @traced\n    func ~Pool() {\n        io.println(\"bye pool\");\n    }\n}\n"
	dir := writeParityModules(t, map[string]string{"dddonor.gb": donor})
	source := `import io;
import reflect;
import dddonor;
func run(): void {
    dddonor.Pool p = dddonor.Pool();
    del p;
}
run();
io.println(reflect.decorators(reflect.method(dddonor.Pool, "~Pool"))[0]["name"]);
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "deco traced\nbefore\nbye pool\ntraced\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
