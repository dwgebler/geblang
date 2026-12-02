package bytecode_test

import "testing"

func TestDirDeclaredNamesAndEnumsParity(t *testing.T) {
	donor := `module tints;

export interface Labelled {
    func shortLabel(): string { return "lbl"; }
}

export enum Tint implements Labelled {
    Pale;

    func toneName(): string { return "tone"; }
}

export class Swatch {
    func getHex(): string { return "#fff"; }
    static func fromHex(string h): Swatch { return Swatch(); }
}

export func dirOf(any value): list { return dir(value); }
`
	source := `
import io;
import tints;

interface Named {
    func shoutLabel(): string { return "!"; }
}

class Box implements Named {
    int size;
    func Box() { this.size = 1; }
    func getColour(): string { return "red"; }
    static func makeBox(): Box { return Box(); }
}

class BigSwatch extends tints.Swatch {
    func HTTPCode(): int { return 200; }
}

enum Colour implements Named {
    Red;

    func getColour(): string { return "c"; }
}

enum Status: int {
    On = 1,
    Off = 0
}

io.println(dir(Box()));
io.println(dir(Box));
io.println(dir(BigSwatch()));
io.println(dir(BigSwatch));
io.println(dir(Colour));
io.println(dir(Colour.Red));
io.println(dir(Status));
io.println(dir(Status.On));
io.println(dir(tints.Tint));
io.println(dir(tints.Tint.Pale));
io.println(tints.dirOf(Colour));
io.println(tints.dirOf(Box()));
`
	want := `["getColour", "shoutLabel", "size"]
["getColour", "makeBox", "shoutLabel", "size"]
["HTTPCode", "getHex"]
["HTTPCode", "fromHex", "getHex"]
["Red", "fromName", "getColour", "shoutLabel", "values"]
["fields", "getColour", "shoutLabel", "variant"]
["Off", "On", "from", "fromName", "tryFrom", "values"]
["fields", "value", "variant"]
["Pale", "fromName", "shortLabel", "toneName", "values"]
["fields", "shortLabel", "toneName", "variant"]
["Red", "fromName", "getColour", "shoutLabel", "values"]
["getColour", "shoutLabel", "size"]
`
	ev, vm := parityModuleOutputs(t, map[string]string{"tints.gb": donor}, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
