package bytecode_test

import "testing"

const enumMethodLabelSource = `import io;
interface Typed {
    func typed(int v): string { return "typed"; }
    func badReturn(): int { return "nope" as any; }
    func thrower(): string { throw ValueError("boom"); }
}
interface SubTyped extends Typed {}
enum Mode implements SubTyped {
    On,
    Off;
    func own(int v): string { return "own"; }
    func ownReturn(): int { return "s" as any; }
    func viaDefault(): string { return this.thrower(); }
}
func failure(callable f): string {
    try {
        f();
    } catch (Error e) {
        list<string> names = [];
        for (frame in e.stackTrace().toList()) {
            names.push(frame["function"]);
        }
        return e.message + " @ " + names.join(",");
    }
    return "no error";
}
any s = "s";
io.println(failure(func(): void { Mode.On.typed(s); }));
io.println(failure(func(): void { Mode.On.own(s); }));
io.println(failure(func(): void { Mode.Off.badReturn(); }));
io.println(failure(func(): void { Mode.Off.ownReturn(); }));
io.println(failure(func(): void { Mode.On.viaDefault(); }));
`

func TestParityEnumMethodsNameTheEnum(t *testing.T) {
	ev, vm := parityOutputs(t, enumMethodLabelSource)
	want := "Mode.typed expects int for parameter 'v', got string @ <closure>,failure,<top level>\n" +
		"Mode.own expects int for parameter 'v', got string @ <closure>,failure,<top level>\n" +
		"Mode.badReturn expects int return, got string @ Mode.badReturn,<closure>,failure,<top level>\n" +
		"Mode.ownReturn expects int return, got string @ Mode.ownReturn,<closure>,failure,<top level>\n" +
		"boom @ Mode.thrower,Mode.viaDefault,<closure>,failure,<top level>\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityImportedEnumMethodsNameTheEnum(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"emldonor.gb": `module emldonor;
export interface Typed {
    func typed(int v): string { return "typed"; }
    func thrower(): string { throw ValueError("boom"); }
}
export interface SubTyped extends Typed {}
export enum Level implements SubTyped {
    Low,
    High;
    func own(int v): string { return "own"; }
}
`})
	source := `import io;
import emldonor;
func failure(callable f): string {
    try {
        f();
    } catch (Error e) {
        list<string> names = [];
        for (frame in e.stackTrace().toList()) {
            names.push(frame["function"]);
        }
        return e.message + " @ " + names.join(",");
    }
    return "no error";
}
any s = "s";
io.println(failure(func(): void { emldonor.Level.Low.typed(s); }).split(" @ ")[0]);
io.println(failure(func(): void { emldonor.Level.High.own(s); }).split(" @ ")[0]);
io.println(failure(func(): void { emldonor.Level.High.thrower(); }).split(" @ ")[1].split(",")[0]);
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "Level.typed expects int for parameter 'v', got string\n" +
		"Level.own expects int for parameter 'v', got string\n" +
		"Level.thrower\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
