package bytecode_test

import "testing"

func TestParityReflectMethodsListsSameModuleInterfaceDefaults(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
import reflect;
interface Coloured {
    func getColour(): string { return "red"; }
}
interface Sized {
    func size(int n): int { return n; }
}
interface Large extends Sized {
    func large(): bool { return true; }
}
class Widget implements Coloured, Sized {}
class Gadget implements Coloured {
    func own(): string { return "own"; }
}
class Thing implements Large {}
class SubWidget extends Widget {}
enum Tone implements Coloured { Light }
io.println(reflect.methods(Widget));
io.println(reflect.methods(Gadget));
io.println(reflect.methods(Thing));
io.println(reflect.methods(SubWidget));
io.println(reflect.methods(Tone));
io.println(reflect.methods(Widget()));
io.println(dir(SubWidget()));
`)
	want := "[\"getColour\", \"size\"]\n[\"getColour\", \"own\"]\n[\"large\", \"size\"]\n[]\n[\"getColour\"]\n[\"getColour\", \"size\"]\n[\"getColour\", \"size\"]\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityReflectMethodsListsCrossModuleInterfaceDefaults(t *testing.T) {
	dir := writeParityModules(t, map[string]string{
		"rid_donor.gb": `module rid_donor;
export interface Sized {
    func size(int n): int { return n; }
}
export interface Big extends Sized {
    func isBig(): bool { return true; }
}
`,
		"rid_mid.gb": `module rid_mid;
import rid_donor;
export class Mid implements rid_donor.Big {
    func own(): string { return "own"; }
}
`,
	})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import reflect;
import rid_donor;
import rid_mid;
class Local implements rid_donor.Big {}
enum Level implements rid_donor.Big { Low }
io.println(reflect.methods(Local));
io.println(reflect.methods(Local()));
io.println(reflect.methods(Level));
io.println(reflect.methods(rid_mid.Mid));
io.println(reflect.methods(rid_mid.Mid()));
io.println(dir(Local()));
io.println(dir(rid_mid.Mid));
`)
	want := "[\"isBig\", \"size\"]\n[\"isBig\", \"size\"]\n[\"isBig\", \"size\"]\n[\"isBig\", \"own\", \"size\"]\n[\"isBig\", \"own\", \"size\"]\n[\"isBig\", \"size\"]\n[\"isBig\", \"own\", \"size\"]\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
