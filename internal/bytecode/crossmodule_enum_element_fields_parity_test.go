package bytecode_test

import "testing"

const enumElemDonor = `module enum_elem_donor;

export enum Colour { Red, Blue }

enum Secret { A, B }

export interface Named {
    func name(): string;
}

export class Point implements Named {
    func name(): string { return "point"; }
}

export class Box<T> {
    ?T item = null;
}

export type Either = string|list<Colour>;

export class Palette {
    list<Colour> colours = [];
    set<Colour> uniq = {};
    dict<string, Colour> byName = {};
    dict<Colour, int> counts = {};
    Colour[] arr = [];
    ?list<Colour> maybe = null;
    list<?Colour> holes = [];
    Either either = "";
    list<list<Colour>> nested = [];
    dict<string, list<Colour>> groups = {};
    list<Point> points = [];
    list<Named> names = [];
    Box<Colour> box = Box<Colour>();
    list<Box<Colour>> boxes = [];
    list<Secret> secrets = [];
    static list<Colour> shared = [];

    func setAll(list<Colour> cs): list<Colour> {
        this.colours = cs;
        return this.colours;
    }
}

export class Sub extends Palette {
    list<Colour> extra = [];
}

export func secrets(): list<Secret> {
    return [Secret.B];
}
`

const enumElemRelay = `module enum_elem_relay;

import enum_elem_donor;

export class Mid extends enum_elem_donor.Palette {
    list<enum_elem_donor.Colour> own = [];
}

export func fill(enum_elem_donor.Palette p): string {
    p.colours = [enum_elem_donor.Colour.Red];
    p.counts = {enum_elem_donor.Colour.Red: 1};
    p.groups = {"g": [enum_elem_donor.Colour.Red]};
    p.colours.push(enum_elem_donor.Colour.Blue);
    return "${p.colours} ${p.counts} ${p.groups}";
}
`

func enumElemModules() map[string]string {
	return map[string]string{"enum_elem_donor.gb": enumElemDonor, "enum_elem_relay.gb": enumElemRelay}
}

func TestParityCrossModuleEnumElementFieldsAliased(t *testing.T) {
	ev, vm := parityModuleOutputs(t, enumElemModules(), `import io;
import enum_elem_donor as d;

let p = d.Palette();
p.colours = [d.Colour.Blue];
p.uniq = {d.Colour.Blue};
p.byName = {"b": d.Colour.Blue};
p.counts = {d.Colour.Blue: 2};
p.arr = [d.Colour.Red];
p.maybe = [d.Colour.Blue];
p.holes = [d.Colour.Blue, null];
p.either = [d.Colour.Red];
p.nested = [[d.Colour.Blue]];
p.groups = {"g": [d.Colour.Red]};
p.points = [d.Point()];
p.names = [d.Point()];
p.box = d.Box<d.Colour>();
p.box.item = d.Colour.Blue;
p.boxes = [d.Box<d.Colour>()];
p.secrets = d.secrets();
p.colours.push(d.Colour.Red);
io.println("${p.colours} ${p.uniq} ${p.byName} ${p.counts} ${p.arr} ${p.maybe}");
io.println("${p.holes} ${p.either} ${p.nested} ${p.groups} ${p.names[0].name()}");
io.println("${p.box.item} ${p.boxes.length()} ${p.secrets} ${p.points.length()}");
`)
	want := "[Colour.Blue, Colour.Red] set{Colour.Blue} {\"b\": Colour.Blue} {Colour.Blue: 2} [Colour.Red] [Colour.Blue]\n" +
		"[Colour.Blue, null] [Colour.Red] [[Colour.Blue]] {\"g\": [Colour.Red]} point\n" +
		"Colour.Blue 1 [Secret.B] 1\n"
	if ev != vm {
		t.Fatalf("parity mismatch\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != want {
		t.Fatalf("output = %q, want %q", vm, want)
	}
}

func TestParityCrossModuleEnumElementFieldsTypedLocalsAndGlobals(t *testing.T) {
	ev, vm := parityModuleOutputs(t, enumElemModules(), `import io;
import enum_elem_donor;

list<enum_elem_donor.Colour> picked = [enum_elem_donor.Colour.Blue];

func run(): void {
    dict<enum_elem_donor.Colour, int> local = {enum_elem_donor.Colour.Red: 3};
    let p = enum_elem_donor.Palette();
    p.colours = picked;
    p.counts = local;
    enum_elem_donor.Palette.shared = picked;
    io.println("${p.colours} ${p.counts} ${enum_elem_donor.Palette.shared}");
    io.println(p.setAll([enum_elem_donor.Colour.Red]));
}
run();
`)
	want := "[Colour.Blue] {Colour.Red: 3} [Colour.Blue]\n[Colour.Red]\n"
	if ev != vm {
		t.Fatalf("parity mismatch\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != want {
		t.Fatalf("output = %q, want %q", vm, want)
	}
}

func TestParityCrossModuleEnumElementFieldsInherited(t *testing.T) {
	ev, vm := parityModuleOutputs(t, enumElemModules(), `import io;
import enum_elem_donor as d;
import enum_elem_relay;

let s = d.Sub();
s.extra = [d.Colour.Blue];
s.colours = [d.Colour.Red];
let m = enum_elem_relay.Mid();
m.own = [d.Colour.Blue];
m.groups = {"x": [d.Colour.Blue]};
io.println("${s.extra} ${s.colours} ${m.own} ${m.groups}");
io.println(enum_elem_relay.fill(d.Palette()));
io.println(enum_elem_relay.fill(m));
`)
	want := "[Colour.Blue] [Colour.Red] [Colour.Blue] {\"x\": [Colour.Blue]}\n" +
		"[Colour.Red, Colour.Blue] {Colour.Red: 1} {\"g\": [Colour.Red]}\n" +
		"[Colour.Red, Colour.Blue] {Colour.Red: 1} {\"g\": [Colour.Red]}\n"
	if ev != vm {
		t.Fatalf("parity mismatch\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != want {
		t.Fatalf("output = %q, want %q", vm, want)
	}
}

func TestParityCrossModuleEnumElementFieldsRejectWrongElements(t *testing.T) {
	ev, vm := parityModuleOutputs(t, enumElemModules(), `import io;
import enum_elem_donor as d;

let p = d.Palette();
try {
    p.colours = ["x"];
} catch (TypeError e) {
    io.println(e.message);
}
try {
    p.counts = {"x": 1};
} catch (TypeError e) {
    io.println(e.message);
}
try {
    p.points = [d.Colour.Red];
} catch (TypeError e) {
    io.println(e.message);
}
try {
    p.colours.push("x");
} catch (TypeError e) {
    io.println(e.message);
}
`)
	want := "cannot assign list to list<Colour> field Palette.colours (element at index 0 is string)\n" +
		"cannot assign dict<string,int> to dict<Colour, int> field Palette.counts\n" +
		"cannot assign list to list<Point> field Palette.points (element at index 0 is Colour)\n" +
		"cannot push string to list<Colour>\n"
	if ev != vm {
		t.Fatalf("parity mismatch\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != want {
		t.Fatalf("output = %q, want %q", vm, want)
	}
}
