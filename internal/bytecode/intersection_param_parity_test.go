package bytecode_test

import "testing"

const intersectionParamDonor = `module ipdonor;
export interface Named {
    func name(): string;
}
export interface Aged {
    func age(): int;
}
export type NamedAged = Named & Aged;
export class Person implements Named, Aged {
    func name(): string { return "person"; }
    func age(): int { return 30; }
}
export class OnlyNamed implements Named {
    func name(): string { return "only"; }
}
export func describe(Named & Aged who): string { return who.name(); }
export func describeAlias(NamedAged who): string { return who.name(); }
export class Greeter {
    func greet(Named & Aged who): string { return "hi " + who.name(); }
}
export class Pair {
    NamedAged who;
    func Pair(Named & Aged who) { this.who = who; }
}
`

const intersectionParamSource = `import io;
import ipdonor;
from ipdonor import describe;

interface Named { func name(): string; }
interface Aged { func age(): int; }
class Both implements Named, Aged {
    func name(): string { return "both"; }
    func age(): int { return 1; }
}
class Child extends Both {}
class Half implements Named {
    func name(): string { return "half"; }
}
class Heir extends ipdonor.Person {}
type NA = Named & Aged;
type MaybeNA = ?NA;
func show(Named & Aged who): string { return who.name(); }
func showAlias(NA who): string { return who.name(); }
func showMaybe(MaybeNA who): string { return who == null ? "none" : who.name(); }
class Shower {
    func show(Named & Aged who): string { return "m " + who.name(); }
}
class Holder {
    NA item;
    func Holder(Named & Aged item) { this.item = item; }
}
class Box<T> {
    func put(Named & Aged who): string { return "box " + who.name(); }
}
func attempt(func f): string {
    try { return "${f()}"; } catch (Error e) { return e.message; }
}
NA both = Both();
any half = Half();
any onlyNamed = ipdonor.OnlyNamed();
io.println(show(Both()));
io.println(show(Child()));
io.println(show(both));
io.println(showAlias(who: Child()));
io.println(showMaybe(null));
io.println(Shower().show(Child()));
io.println(Holder(Both()).item.name());
Box<int> box = Box<int>();
io.println(box.put(Both()));
io.println(ipdonor.describe(Heir()));
io.println(describe(ipdonor.Person()));
io.println(ipdonor.describeAlias(who: ipdonor.Person()));
io.println(ipdonor.Greeter().greet(Heir()));
io.println(ipdonor.Pair(ipdonor.Person()).who.name());
io.println(attempt(func(): any { return show(half); }));
io.println(attempt(func(): any { return showAlias(who: half); }));
io.println(attempt(func(): any { return showMaybe(half); }));
io.println(attempt(func(): any { return Shower().show(half); }));
io.println(attempt(func(): any { return Holder(half); }));
io.println(attempt(func(): any { return box.put(half); }));
io.println(attempt(func(): any { return ipdonor.describe(onlyNamed); }));
io.println(attempt(func(): any { return describe(who: onlyNamed); }));
io.println(attempt(func(): any { return ipdonor.describeAlias(onlyNamed); }));
io.println(attempt(func(): any { return ipdonor.Greeter().greet(onlyNamed); }));
io.println(attempt(func(): any { return ipdonor.Pair(onlyNamed); }));
`

func TestParityIntersectionParametersAcrossCallKinds(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"ipdonor.gb": intersectionParamDonor})
	ev, vm := parityOutputsModulesDir(t, dir, intersectionParamSource)
	want := "both\nboth\nboth\nboth\nnone\nm both\nboth\nbox both\n" +
		"person\nperson\nperson\nhi person\nperson\n" +
		"show expects Named & Aged for parameter 'who', got Half\n" +
		"showAlias expects Named & Aged for parameter 'who', got Half\n" +
		"showMaybe expects ?Named & ?Aged for parameter 'who', got Half\n" +
		"Shower.show expects Named & Aged for parameter 'who', got Half\n" +
		"Holder expects Named & Aged for parameter 'item', got Half\n" +
		"Box.put expects Named & Aged for parameter 'who', got Half\n" +
		"describe expects Named & Aged for parameter 'who', got OnlyNamed\n" +
		"describe expects Named & Aged for parameter 'who', got OnlyNamed\n" +
		"describeAlias expects Named & Aged for parameter 'who', got OnlyNamed\n" +
		"Greeter.greet expects Named & Aged for parameter 'who', got OnlyNamed\n" +
		"Pair expects Named & Aged for parameter 'who', got OnlyNamed\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}
