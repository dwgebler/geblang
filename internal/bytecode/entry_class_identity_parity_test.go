package bytecode_test

import "testing"

var entryIdentityModules = map[string]string{
	"lib.gb": `module lib;
export class Part {}
export class Box<T> { T v; func Box(T v) { this.v = v; } }
export interface Shape { func area(): int; }
export class Sq implements Shape { func area(): int { return 1; } }
export enum Color { Red, Green }
export class Base {}
export class Kid extends Base {}
`,
	"app.gb": `module app;
import lib;
class Part {}
func o1(Part p): string { return "part"; }
func o1(any p): string { return "any"; }
func o2(Part p): string { return "part"; }
func o2(int p): string { return "int"; }
func p2(?Part p): int { return 2; }
func message(callable body): string {
    try { return "ok ${body()}"; } catch (Error e) { return e.message; }
}
export func run(): list<string> {
    any lp = lib.Part();
    any cb = o1;
    return [
        message(() => o1(lp)),
        message(() => o2(lp)),
        message(() => cb(lp)),
        message(() => p2(lp)),
        message(() => o2(Part())),
    ];
}
`,
}

const entryIdentityPrelude = `import io;
import lib;
func message(callable body): string {
    try { return "ok ${body()}"; } catch (Error e) { return e.message; }
}
`

const entryIdentityDecls = `
class Part {}
class Box<T> { T v; func Box(T v) { this.v = v; } }
interface Shape { func area(): int; }
enum Color { Red, Green }
class Base {}
class Kid extends Base {}
`

func TestParityEntryScriptTypesKeepModuleIdentityInSignatures(t *testing.T) {
	ev, vm := parityModuleOutputs(t, entryIdentityModules, entryIdentityPrelude+`
func p1(Part p): int { return 1; }
func p2(?Part p): int { return 2; }
func p3(Part|int p): int { return 3; }
func p4(list<Part> p): int { return 4; }
func p5(dict<string, Part> p): int { return 5; }
func r1(): Part { any x = lib.Part(); return x; }
func g1(): generator<Part> { any x = lib.Part(); yield x; }
func p6(Shape s): int { return 6; }
func p7(Color c): int { return 7; }
func p8(Base b): int { return 8; }
func p9(Box<int> b): int { return 9; }
func p10(Part[] ps): int { return 10; }
func p11(set<Part> s): int { return 11; }
func p12(Part ...ps): int { return 12; }
`+entryIdentityDecls+`
any lp = lib.Part();
any sq = lib.Sq();
any red = lib.Color.Red;
any kid = lib.Kid();
any box = lib.Box<int>(1);
io.println(message(() => p1(lp)));
io.println(message(() => p2(lp)));
io.println(message(() => p3(lp)));
io.println(message(() => p4([lp])));
io.println(message(() => p5({"a": lp})));
io.println(message(() => r1()));
io.println(message(func(): any { for (x in g1()) { return x; } return 0; }));
io.println(message(() => p6(sq)));
io.println(message(() => p7(red)));
io.println(message(() => p8(kid)));
io.println(message(() => p9(box)));
io.println(message(() => p10([lp])));
io.println(message(() => p11({lp})));
io.println(message(() => p12(Part(), lp)));
io.println(message(() => p1(Part()) + p8(Kid()) + p7(Color.Red) + p9(Box<int>(1))));
`)
	want := `p1 expects Part for parameter 'p', got lib.Part
p2 expects ?Part for parameter 'p', got lib.Part
p3 expects Part | int for parameter 'p', got lib.Part
p4 expects list<Part> for parameter 'p', got list (element at index 0 is lib.Part)
p5 expects dict<string, Part> for parameter 'p', got dict (value for key a is lib.Part)
r1 expects Part return, got lib.Part
g1 expects Part yield, got lib.Part
p6 expects Shape for parameter 's', got Sq
p7 expects Color for parameter 'c', got lib.Color
p8 expects Base for parameter 'b', got Kid
p9 expects Box<int> for parameter 'b', got lib.Box<int>
p10 expects Part[] for parameter 'ps', got list (element at index 0 is lib.Part)
p11 expects set<Part> for parameter 's', got set (element <lib.Part> is lib.Part)
p12 expects Part for parameter 'ps', got lib.Part
ok 25
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestParityEntryScriptTypesKeepModuleIdentityInMembers(t *testing.T) {
	ev, vm := parityModuleOutputs(t, entryIdentityModules, entryIdentityPrelude+`
class Early {
    Part f;
    list<Part> items = [];
    func take(Part p): int { return 1; }
    func give(): Part { any x = lib.Part(); return x; }
    static func stake(Part p): int { return 2; }
}
class Sub extends Early {}
func first<T>(T x): T { return x; }
`+entryIdentityDecls+`
any lp = lib.Part();
io.println(message(() => Early().take(lp)));
io.println(message(() => Sub().take(lp)));
io.println(message(() => Early().give()));
io.println(message(() => Early.stake(lp)));
io.println(message(func(): void { any h = Early(); h.f = lp; }));
io.println(message(func(): void { any h = Sub(); h.f = lp; }));
io.println(message(func(): void { any h = Early(); h.items.push(lp); }));
io.println(message(func(): void { Part x = first<Part>(lp); }));
io.println(message(func(): void { list<Part> xs = []; any a = xs; a.push(lp); }));
io.println(message(() => lp as Part));
io.println(message(() => "${lp instanceof Part}"));
io.println(message(() => Early().take(Part()) + Sub().take(Part())));
`)
	want := `Early.take expects Part for parameter 'p', got lib.Part
Early.take expects Part for parameter 'p', got lib.Part
Early.give expects Part return, got lib.Part
Early.stake expects Part for parameter 'p', got lib.Part
cannot assign lib.Part to Part field Early.f
cannot assign lib.Part to Part field Sub.f
cannot push lib.Part to list<Part>
first expects Part for parameter 'x', got lib.Part
cannot push lib.Part to list<Part>
cannot cast lib.Part to Part
ok false
ok 2
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestParityOverloadSelectionMatchesClassesByModule(t *testing.T) {
	ev, vm := parityModuleOutputs(t, entryIdentityModules, entryIdentityPrelude+`
import app;
class Part {}
func o1(Part p): string { return "part"; }
func o1(any p): string { return "any"; }
func o2(Part p): string { return "part"; }
func o2(int p): string { return "int"; }
func inner(any v): string { return o1(v); }
any lp = lib.Part();
any cb = o1;
io.println(message(() => o1(lp)));
io.println(message(() => o2(lp)));
io.println(message(() => inner(lp)));
io.println(message(() => cb(lp)));
io.println(message(() => o2(Part())));
io.println(message(() => o1(Part())));
for (line in app.run()) { io.println(line); }
`)
	want := `ok any
no matching overload for o2
ok any
ok any
ok part
ambiguous overload for o1
ok any
no matching overload for o2
ok any
p2 expects ?app.Part for parameter 'p', got lib.Part
ok part
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
