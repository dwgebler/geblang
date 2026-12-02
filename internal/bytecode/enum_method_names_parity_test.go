package bytecode_test

import "testing"

const enumMethodNamesDonor = `module shades;

export interface Labelled {
    func shortLabel(): string { return "lbl"; }
}

export enum Shade implements Labelled {
    Pale;

    func toneName(): string { return "tone"; }
}
`

func TestEnumMethodNamesKeepDeclaredSpellingParity(t *testing.T) {
	source := `
import io;
import reflect;
import shades;

interface Named {
    func shoutLabel(): string { return "!"; }
}

enum Colour implements Named {
    Red;

    func getColour(): string { return "c"; }
}

enum Mixed implements shades.Labelled {
    One;

    func HTTPCode(): int { return 200; }
}

io.println(reflect.methods(Colour));
io.println(reflect.methods(Mixed));
io.println(reflect.methods(shades.Shade));
io.println(reflect.method(Colour.Red, "getColour")());
`
	want := "[\"getColour\", \"shoutLabel\"]\n[\"HTTPCode\", \"shortLabel\"]\n[\"shortLabel\", \"toneName\"]\nc\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"shades.gb": enumMethodNamesDonor}, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
