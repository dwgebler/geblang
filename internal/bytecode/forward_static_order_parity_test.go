package bytecode_test

import "testing"

const forwardStaticOrderSource = `import io;
func mark(string s): string {
    io.println("init " + s);
    return s;
}
func wrap(callable fn): callable {
    io.println("wrap");
    return fn;
}
io.println("start");
class Late extends Mid {
    static string tag = mark("Late");
}
io.println("after Late");
class Mid extends Base {
    static string tag = mark("Mid");
}
class Base {
    @wrap
    func hello(): string {
        return "hi";
    }
    static string tag = mark("Base");
}
class Other {
    static string tag = mark("Other");
}
io.println(Late.tag + Mid.tag + Base.tag + Other.tag + Late().hello());
`

func TestParityForwardExtendsRunsStaticInitialisersInSourceOrder(t *testing.T) {
	ev, vm := parityOutputs(t, forwardStaticOrderSource)
	want := "start\ninit Late\nafter Late\ninit Mid\nwrap\ninit Base\ninit Other\nLateMidBaseOtherhi\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityForwardExtendsDefersStaticInitialiserErrors(t *testing.T) {
	dir := writeParityModules(t, map[string]string{})
	source := `import io;
func boom(): string {
    throw ValueError("boom");
}
io.println("start");
class Late extends Base {}
io.println("mid");
class Base {
    static string tag = boom();
}
io.println("end");
`
	ev, vm, evErr, vmErr := parityModulesDirWithErrors(t, dir, source)
	if ev != "start\nmid\n" || vm != ev || evErr == nil || vmErr == nil {
		t.Fatalf("evaluator %q (%v), vm %q (%v)", ev, evErr, vm, vmErr)
	}
}

func TestParityImportedForwardExtendsStaticOrder(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"fsodonor.gb": `module fsodonor;
import io;
func mark(string s): string {
    io.println("init " + s);
    return s;
}
export class Late extends Base {
    static string tag = mark("Late");
}
export class Base {
    static string tag = mark("Base");
}
`})
	source := `import io;
import fsodonor;
io.println(fsodonor.Late.tag + fsodonor.Base.tag);
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "init Late\ninit Base\nLateBase\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
