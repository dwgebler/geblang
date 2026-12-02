package bytecode_test

import "testing"

func TestReflectMethodOnEnumIsReceiverFirstParity(t *testing.T) {
	donor := `module hues;
import reflect;

export interface Labelled {
    func shortLabel(): string { return "lbl:" + this.variant; }
}

export enum Hue implements Labelled {
    Pale,
    Dark;

    func toneName(string suffix = "!"): string { return "tone:" + this.variant + suffix; }
}

export func callUnbound(any enumValue, string name, any variant): any {
    any m = reflect.method(enumValue, name);
    return m(variant);
}
`
	source := `
import io;
import reflect;
import hues;

enum Colour {
    Red,
    Green;

    func getColour(): string { return "c:" + this.variant; }
    func tag(string prefix, int n = 1): string { return "${prefix}${this.variant}${n}"; }
    func pick(int n): string { return "int"; }
    func pick(string s): string { return "string"; }
}

enum Other { Red; }

func probe(string label, any f): void {
    try {
        io.println("${label} ${f()}");
    } catch (TypeError e) {
        io.println("${label} TypeError: ${e.message}");
    }
}

any get = reflect.method(Colour, "getColour");
any tag = reflect.method(Colour, "TAG");
any pick = reflect.method(Colour, "pick");
any tone = reflect.method(hues.Hue, "toneName");
any label = reflect.method(hues.Hue, "shortLabel");
probe("own", func(): any { return get(Colour.Green); });
probe("defaults", func(): any { return tag(Colour.Red, ">"); });
probe("named", func(): any { return tag(Colour.Red, prefix: "<", n: 3); });
probe("overloadInt", func(): any { return pick(Colour.Red, 1); });
probe("overloadString", func(): any { return pick(Colour.Red, "x"); });
probe("imported", func(): any { return tone(hues.Hue.Dark); });
probe("importedNamed", func(): any { return tone(hues.Hue.Dark, suffix: "?"); });
probe("importedDefault", func(): any { return label(hues.Hue.Pale); });
probe("inDonor", func(): any { return hues.callUnbound(Colour, "getColour", Colour.Red); });
probe("otherEnum", func(): any { return get(Other.Red); });
probe("noReceiver", func(): any { return get(); });
probe("string", func(): any { return get("Red"); });
probe("missing", func(): any { return reflect.method(Colour, "nope") == null; });
probe("params", func(): any { return reflect.parameters(reflect.method(Colour, "tag")).map(func(dict<string, any> p): any { return p["name"]; }); });
`
	want := `own c:Green
defaults >Red1
named <Red3
overloadInt int
overloadString string
imported tone:Dark!
importedNamed tone:Dark?
importedDefault lbl:Pale
inDonor c:Red
otherEnum TypeError: Colour.getColour expects a Colour variant as its first argument, got Other
noReceiver TypeError: Colour.getColour expects a Colour variant as its first argument, got no arguments
string TypeError: Colour.getColour expects a Colour variant as its first argument, got string
missing true
params ["prefix", "n"]
`
	ev, vm := parityModuleOutputs(t, map[string]string{"hues.gb": donor}, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
