package bytecode_test

import "testing"

const classEffectOrderHelpers = `import io;
func note(any target, string label): any {
    io.println("deco " + label);
    return target;
}
func fieldNote(string label, any v): any {
    io.println("field " + label);
    return v;
}
func mk(string s): int {
    io.println("static " + s);
    return 1;
}
func seal(any cls, string label): any {
    io.println("class " + label + " ${cls.first}${cls.last}");
    return cls;
}
`

const classEffectOrderBody = `@seal("Base")
class Base {
    static int first = mk("Base.first");
    @note("Base.ctor")
    func Base() {}
    @fieldNote("Base.f")
    int f = 0;
    @note("Base.sm")
    static func sm(): int { return 2; }
    static int mid = mk("Base.mid");
    @note("Base.m")
    func m(): int { return 3; }
    static int last = mk("Base.last");
}
`

const classEffectOrderWant = "static Base.first\ndeco Base.ctor\ndeco Base.sm\nstatic Base.mid\ndeco Base.m\nstatic Base.last\nclass Base 11\n"

func TestParityClassEffectsRunInMemberOrderThenClassDecorator(t *testing.T) {
	ev, vm := parityOutputs(t, classEffectOrderHelpers+classEffectOrderBody+"io.println(\"${Base().m()} ${Base.sm()}\");\n")
	want := classEffectOrderWant + "field Base.f\n3 2\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityForwardLinkedClassEffectsKeepSourceOrder(t *testing.T) {
	source := classEffectOrderHelpers + `io.println("start");
@seal("Late")
class Late extends Base {
    static int first = mk("Late.first");
    @note("Late.m")
    func m(): int { return 4; }
    static int last = mk("Late.last");
}
io.println("after Late");
` + classEffectOrderBody + "io.println(\"${Late().m()}\");\n"
	ev, vm := parityOutputs(t, source)
	want := "start\nstatic Late.first\ndeco Late.m\nstatic Late.last\nclass Late 11\nafter Late\n" + classEffectOrderWant + "field Base.f\n4\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityImportedClassEffectsRunInMemberOrder(t *testing.T) {
	donor := "module ceodonor;\n" + classEffectOrderHelpers + "export " + classEffectOrderBody
	dir := writeParityModules(t, map[string]string{"ceodonor.gb": donor})
	ev, vm := parityOutputsModulesDir(t, dir, "import io;\nimport ceodonor;\nio.println(\"${ceodonor.Base().m()}\");\n")
	want := classEffectOrderWant + "field Base.f\n3\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityClassDecoratorRunsBeforeTheNameBinds(t *testing.T) {
	source := `import io;
func peek(any cls): any {
    try {
        io.println("sees ${Box}");
    } catch (RuntimeError e) {
        io.println(e.message);
    }
    return cls;
}
func mk(): int {
    io.println("static");
    return 1;
}
@peek
class Box {
    static int n = mk();
}
io.println(Box.n);
`
	ev, vm := parityOutputs(t, source)
	want := "static\n\"Box\" is not declared\n1\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
