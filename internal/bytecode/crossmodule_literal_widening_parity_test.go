package bytecode_test

import "testing"

const literalWideningDonor = `module lw_donor;

export interface Growable {
    func grow(float k): string { return "grow ${k}"; }
}

export class Shape implements Growable {
    func scale(float k): string { return "scale ${k}"; }
    func mix(int a, float k): string { return "mix ${a} ${k}"; }
    func exact(decimal d): string { return "exact ${d}"; }
    func pick(int a): string { return "int ${a}"; }
    func pick(float a, float b): string { return "float ${a} ${b}"; }
    static func make(float k): string { return "make ${k}"; }
}

export class Square extends Shape {}

export func scaled(Shape s): string {
    return s.scale(2) + "|" + s.mix(1, 2) + "|" + s.exact(3) + "|" + s.grow(4) + "|" + s.pick(5) + "|" + s.pick(6, 7);
}

export func scaledNamed(Shape s): string {
    return s.scale(k: 2) + "|" + s.mix(k: 3, a: 1) + "|" + s.grow(k: 4);
}

export func grown(Growable g): string { return g.grow(5); }
`

func TestParityCrossModuleLiteralWideningOnImporterSubclass(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"lw_donor.gb": literalWideningDonor})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import lw_donor;

class Local extends lw_donor.Shape {}
class Deeper extends Local {}
class Override extends lw_donor.Shape {
    func scale(float k): string { return "override(" + parent.scale(k) + ")"; }
}
class Mine extends lw_donor.Square {}
class Own implements lw_donor.Growable {}

io.println(lw_donor.scaled(Local()));
io.println(lw_donor.scaled(Deeper()));
io.println(lw_donor.scaled(Override()));
io.println(lw_donor.scaled(Mine()));
io.println(lw_donor.scaledNamed(Deeper()));
io.println(lw_donor.grown(Own()));
io.println(Deeper().mix(k: 3, a: 1));
io.println(Own().grow(4) + " " + Own().grow(k: 4));
io.println(Mine.make(2) + " " + Mine.make(k: 3));
`)
	want := "scale 2|mix 1 2|exact 3.0|grow 4|int 5|float 6 7\n" +
		"scale 2|mix 1 2|exact 3.0|grow 4|int 5|float 6 7\n" +
		"override(scale 2)|mix 1 2|exact 3.0|grow 4|int 5|float 6 7\n" +
		"scale 2|mix 1 2|exact 3.0|grow 4|int 5|float 6 7\n" +
		"scale 2|mix 1 3|grow 4\n" +
		"grow 5\n" +
		"mix 1 3\n" +
		"grow 4 grow 4\n" +
		"make 2 make 3\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityCrossModuleNamedArgsOnImporterSubclass(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"lw_named.gb": `module lw_named;
export class Base {
    func pair(string a, string b): string { return "${a}-${b}"; }
}
export func viaNamed(Base x): string { return x.pair(b: "B", a: "A"); }
`})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import lw_named;
class Sub extends lw_named.Base {}
class Deeper extends Sub {}
io.println(lw_named.viaNamed(lw_named.Base()));
io.println(lw_named.viaNamed(Sub()));
io.println(lw_named.viaNamed(Deeper()));
`)
	want := "A-B\nA-B\nA-B\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
