package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const overloadedDefaultsSrc = `import io;

interface Fancy {
    func pick(int a): string { return "int ${a}"; }
    func pick(string a): string { return "str ${a}"; }
}
interface Left extends Fancy {}
interface Right extends Fancy {}
class Deco implements Fancy {}
class Sub extends Deco {}
class Diamond implements Left, Right {}
class Own implements Fancy {
    func pick(int a): string { return "own ${a}"; }
}
enum Mode implements Fancy {
    On;
}
enum Hue {
    Red;
    func pick(int a): string { return "hue int ${a}"; }
    func pick(string a): string { return "hue str ${a}"; }
}

Fancy f = Sub();
io.println([Deco().pick(1), Deco().pick("a"), Sub().pick(2), Sub().pick("b")]);
io.println([Diamond().pick(3), Diamond().pick("c"), f.pick(4), f.pick(a: "d")]);
io.println([Mode.On.pick(5), Mode.On.pick(a: "e"), Hue.Red.pick(6), Hue.Red.pick(a: "f"), Own().pick(7)]);
func held = Sub().pick;
func shade = Mode.On.pick;
io.println([held("g"), shade("h"), shade(8)]);
any bad = true;
for (func call in [func(): any { return Sub().pick(bad); }, func(): any { return Mode.On.pick(a: bad); }, func(): any { return Hue.Red.pick(a: bad); }]) {
    try {
        call();
    } catch (Error e) {
        io.println(e.message);
    }
}
`

func TestInterfaceOverloadedDefaultsParity(t *testing.T) {
	ev, vm := parityOutputs(t, overloadedDefaultsSrc)
	if ev != vm {
		t.Fatalf("evaluator/VM mismatch:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "[\"int 1\", \"str a\", \"int 2\", \"str b\"]\n" +
		"[\"int 3\", \"str c\", \"int 4\", \"str d\"]\n" +
		"[\"int 5\", \"str e\", \"hue int 6\", \"hue str f\", \"own 7\"]\n" +
		"[\"str g\", \"str h\", \"int 8\"]\n" +
		"no matching overload for Sub.pick\nno matching overload for Mode.pick\nno matching overload for Hue.pick\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s", ev)
	}
}

func TestInterfaceOverloadedDefaultsCrossModuleParity(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"ovdefs.gb": `module ovdefs;

export interface Fancy {
    func pick(int a): string { return "int ${a}"; }
    func pick(string a): string { return "str ${a}"; }
}
export interface Left extends Fancy {}
export interface Right extends Fancy {}
export interface Measure {
    func size(float a): string { return "float ${a}"; }
    func size(string a): string { return "str ${a}"; }
}
export interface Holder<T> {
    func put(T v): string { return "put ${v}"; }
    func put(T v, int n): string { return "put ${v} x${n}"; }
}
export class Donor implements Fancy {}
export enum Shade implements Fancy {
    Dark;
}
export enum Hue {
    Red;
    func pick(int a): string { return "hue int ${a}"; }
    func pick(string a): string { return "hue str ${a}"; }
}
`,
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src := `import io;
import ovdefs;

interface Local extends ovdefs.Fancy {}
class Deco implements ovdefs.Fancy {}
class Sub extends Deco {}
class Diamond implements ovdefs.Left, ovdefs.Right {}
class ViaLocal implements Local {}
class DonorSub extends ovdefs.Donor {}
class M implements ovdefs.Measure {}
class G<T> implements ovdefs.Holder<T> {}
enum Tone implements ovdefs.Fancy {
    Warm;
}

ovdefs.Fancy f = Sub();
io.println([Deco().pick(1), Deco().pick("a"), Sub().pick(2), Sub().pick("b"), Diamond().pick(3), Diamond().pick("c")]);
io.println([ViaLocal().pick(4), ViaLocal().pick("d"), DonorSub().pick(5), DonorSub().pick("e"), f.pick(6), f.pick(a: "f")]);
io.println([Tone.Warm.pick(7), Tone.Warm.pick(a: "g"), ovdefs.Shade.Dark.pick(8), ovdefs.Shade.Dark.pick("h"), ovdefs.Hue.Red.pick(9), ovdefs.Hue.Red.pick(a: "i")]);
io.println([M().size(2), M().size("j"), G<int>().put(3), G<int>().put(4, n: 5)]);
func held = Sub().pick;
func shade = Tone.Warm.pick;
io.println([held("k"), shade("l"), shade(10)]);
any bad = true;
for (func call in [func(): any { return Sub().pick(a: bad); }, func(): any { return Tone.Warm.pick(bad); }, func(): any { return ovdefs.Hue.Red.pick(bad); }, func(): any { return ovdefs.Donor().pick(bad); }]) {
    try {
        call();
    } catch (Error e) {
        io.println(e.message);
    }
}
`
	ev, vm := parityOutputsModulesDir(t, dir, src)
	if ev != vm {
		t.Fatalf("evaluator/VM mismatch:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "[\"int 1\", \"str a\", \"int 2\", \"str b\", \"int 3\", \"str c\"]\n" +
		"[\"int 4\", \"str d\", \"int 5\", \"str e\", \"int 6\", \"str f\"]\n" +
		"[\"int 7\", \"str g\", \"int 8\", \"str h\", \"hue int 9\", \"hue str i\"]\n" +
		"[\"float 2\", \"str j\", \"put 3\", \"put 4 x5\"]\n" +
		"[\"str k\", \"str l\", \"int 10\"]\n" +
		"no matching overload for Sub.pick\nno matching overload for Tone.pick\nno matching overload for Hue.pick\nno matching overload for Donor.pick\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s", ev)
	}
}

func TestInterfaceDefaultConflictsStillErrorParity(t *testing.T) {
	dir := t.TempDir()
	donor := "module cdefs;\n\nexport interface A {\n    func pick(int a): string { return \"A\"; }\n}\nexport interface B {\n    func pick(int a): string { return \"B\"; }\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "cdefs.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"class Both inherits multiple defaults for pick from A and B; class must override": "import io;\nimport cdefs;\nclass Both implements cdefs.A, cdefs.B {}\nio.println(Both().pick(1));\n",
		"enum Both inherits multiple defaults for pick from A and B; enum must override":   "import io;\nimport cdefs;\nenum Both implements cdefs.A, cdefs.B {\n    X;\n}\nio.println(\"defined\");\nio.println(Both.X.pick(1));\n",
	}
	for want, src := range cases {
		evOut, vmOut, evErr, vmErr := parityModulesDirWithErrors(t, dir, src)
		if evOut != "" || vmOut != "" {
			t.Fatalf("conflict must fail before running:\nevaluator: %q\nvm: %q", evOut, vmOut)
		}
		if evErr == nil || !strings.Contains(evErr.Error(), want) {
			t.Fatalf("evaluator error %v, want %q", evErr, want)
		}
		if vmErr == nil || !strings.Contains(vmErr.Error(), want) {
			t.Fatalf("vm error %v, want %q", vmErr, want)
		}
	}
	local := "import io;\ninterface A {\n    func pick(int a): string { return \"A\"; }\n}\ninterface B {\n    func pick(int a): string { return \"B\"; }\n}\nenum Both implements A, B {\n    X;\n}\nio.println(Both.X.pick(1));\n"
	_, _, evErr, vmErr := arrowOutputs(t, local)
	want := "enum Both inherits multiple defaults for pick from A and B; enum must override"
	if evErr == nil || !strings.Contains(evErr.Error(), want) || vmErr == nil || !strings.Contains(vmErr.Error(), want) {
		t.Fatalf("errors %v / %v, want %q", evErr, vmErr, want)
	}
}
