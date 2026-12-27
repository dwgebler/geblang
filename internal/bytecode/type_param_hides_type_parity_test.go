package bytecode_test

import (
	"testing"
)

// Every declaration here uses Item as a type parameter while Item also names a type of the file.
const itemParameterCode = `
export interface Source<Item> { func one(): Item; func all(): list<Item> { return [this.one()]; } func kind(): string { return "${Item.type}"; } }
export class Words implements Source<string> { func one(): string { return "w"; } }
export class Box<Item> {
    Item value;
    list<Item> items = [];
    dict<string, Item> named = {};
    func Box(Item value) { this.value = value; this.items.push(value); this.named["k"] = value; }
    func both(): list<Item> { return [this.value, ...this.items]; }
    func maybe(): ?Item { return this.value; }
    func again(): Box<Item> { return Box<Item>(this.value); }
    func fits(any v): string { return "${v instanceof Item} ${v instanceof list<Item>} ${v instanceof Box<Item>}"; }
    func matched(any v): string { return match (v) { case Item i => "one"; case list<Item> l => "list"; default => "none"; }; }
    func cast(any v): Item { return v as Item; }
    func set(any v): string { try { Item next = v; this.value = next; return "set"; } catch (TypeError e) { return "refused"; } }
    func kind(): string { return "${Item.type}"; }
    func mapped(): list<Item> { return this.items.map(func(Item i): Item { return i; }); }
    func sizes(): list<int> { return this.items.map((i) => 1); }
    func each(): generator<Item> { yield this.value; }
    async func later(Item v): list<Item> { return [v]; }
}
export class Sub<Item> extends Box<Item> { func Sub(Item value) { parent(value); } func twice(): list<Item> { return [...parent.both(), this.value]; } }
export class Fixed extends Box<string> { func Fixed() { parent("f"); } }
export func wrap<Item>(Item value): list<Item> { list<Item> out = []; out.push(value); return out; }
export func nested<Item>(Item value): Box<list<Item>> { return Box<list<Item>>([value]); }
export func closed<Item>(Item value): any { return func(any v): bool { return v instanceof Item; }; }
export func form<Item>(Item value): string { func pick(Item v): string { return "one"; } func pick(list<Item> v): string { return "list"; } return pick(value) + " " + pick([value]); }
export func show(): void {
    Box<string> box = Box<string>("a");
    list<string> both = box.both();
    io.println("${both} ${box.maybe()} ${box.named} ${box.again().value}");
    io.println(box.fits("x")); io.println(box.fits(["x"])); io.println(box.fits(Box<string>("x"))); io.println(box.fits(1)); io.println(box.fits(Box<int>(1)));
    io.println("${box.matched("x")} ${box.matched(["x"])} ${box.matched(1)}");
    any number = 1;
    io.println("${box.cast(number)} ${box.set(number)} ${box.set("b")} ${box.kind()}");
    io.println("${box.mapped()} ${box.sizes()}");
    for (string s in box.each()) { io.println(s); }
    io.println(await box.later("l"));
    io.println("${Sub<string>("s").twice()} ${Fixed().both()} ${Fixed().kind()}");
    io.println("${Words().all()} ${Words().kind()}");
    list<string> wrapped = wrap("w");
    io.println("${wrapped} ${nested("n").value} ${closed("c")("d")} ${closed("c")(1)} ${form("p")}");
}
`

const itemParameterOutput = `["a", "a"] a {"k": "a"} a
true false false
false true false
false false true
false false false
false false false
one list none
1 refused set string
["a"] [1]
b
["l"]
["s", "s", "s"] ["f", "f"] string
["w"] string
["w"] ["n"] true false one list
`

func TestTypeParameterHidesType_TheParameterWinsEverywhere(t *testing.T) {
	cases := []struct{ name, declares string }{
		{"no type of that name", ""},
		{"class", `export class Item { int n = 1; }`},
		{"generic class", `export class Item<Q> { }`},
		{"interface", `export interface Item { func other(): int; }`},
		{"enum", `export enum Item { One; Two; }`},
		{"alias", `export type Item = int;`},
		{"imported class", `from far import Item;`},
		{"imported interface", `from far import Named as Item;`},
		{"imported enum", `from far import Colour as Item;`},
		{"imported alias", `from far import Number as Item;`},
	}
	const far = `module far;
export class Item { int n = 1; }
export interface Named { func name(): string; }
export enum Colour { Red; Blue; }
export type Number = int;
`
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code := "import io;\n" + tc.declares + itemParameterCode
			modules := map[string]string{"far.gb": far, "lib.gb": "module lib;\n" + code}

			oneFileEv, oneFileVM := parityModuleOutputs(t, modules, code+"show();\n")
			moduleEv, moduleVM := parityModuleOutputs(t, modules, "import lib;\nlib.show();\n")

			for way, got := range map[string]string{"evaluator": oneFileEv, "vm": oneFileVM, "evaluator, in a module": moduleEv, "vm, in a module": moduleVM} {
				if got != itemParameterOutput {
					t.Fatalf("%s printed\n%s\nwant\n%s", way, got, itemParameterOutput)
				}
			}
		})
	}
}

func TestTypeParameterHidesType_TypesOfTheCallerKeepTheirModule(t *testing.T) {
	modules := map[string]string{"lib.gb": "module lib;\nimport io;\nexport class Item { string from = \"lib\"; }\nexport class Other { }\n" + itemParameterCode}
	const program = `
import io;
import lib;
class Shape { }
any shape = Shape();
any item = lib.Item();
any other = lib.Other();
io.println(lib.Box<Shape>(Shape()).fits(shape));
io.println(lib.Box<Shape>(Shape()).fits(item));
io.println(lib.Box<lib.Item>(lib.Item()).fits(item));
io.println(lib.Box<lib.Item>(lib.Item()).fits([item]));
io.println(lib.Box<lib.Item>(lib.Item()).fits(other));
io.println(lib.Box<lib.Other>(lib.Other()).fits(item));
io.println(lib.Box<lib.Other>(lib.Other()).set(item));
io.println(lib.Box<lib.Item>(lib.Item()).kind());
io.println(lib.Box<Shape>(Shape()).again().fits([shape]));
`
	const want = "true false false\nfalse false false\ntrue false false\nfalse true false\nfalse false false\nfalse false false\nrefused\nItem\nfalse true false\n"

	ev, vm := parityModuleOutputs(t, modules, program)

	if ev != want || vm != want {
		t.Fatalf("evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, want)
	}
}

func TestTypeParameterHidesType_AsAValue(t *testing.T) {
	const program = `
import io;
class Item { string s; func Item(string s) { this.s = "item " + s; } static func who(): string { return "Item"; } }
class Shape { string s; func Shape(string s) { this.s = "shape " + s; } static func who(): string { return "Shape"; } }
class Maker<Item> {
    func make(): any { return Item("m"); }
    func who(): string { return Item.who(); }
    func text(): string { return "${Item}"; }
    static func plain(): any { return Item("p"); }
}
func make<Item>(Item like): any { return Item("f"); }
func local<Item>(Item like): string { string Item = "own"; return Item; }
func outside(): any { return Item("o"); }
io.println((Maker<Shape>().make() as Shape).s);
io.println(Maker<Shape>().who());
io.println(Maker<Shape>().text());
io.println((Maker.plain() as Item).s);
io.println((make(Shape("x")) as Shape).s);
io.println(local(1));
io.println((outside() as Item).s);
io.println("${(func(): string { func inner<Item>(Item v): string { return Item.who(); } return inner(Shape("i")); })()}");
try { Maker().make(); } catch (Error e) { io.println(e.message); }
`
	const want = "shape m\nShape\n<class Shape>\nitem p\nshape f\nown\nitem o\nShape\ntype parameter Item of Maker.make is not bound; pass a type argument\n"

	ev, vm := parityOutputs(t, program)

	if ev != want || vm != want {
		t.Fatalf("evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, want)
	}
}

func TestTypeParameterHidesType_MessagesKeepTheWrittenName(t *testing.T) {
	const program = `
import io;
import reflect;
class Item { }
class Box<Item> { Item value; func Box(Item value) { this.value = value; } func set(any v): void { Item next = v; } func back(any v): list<Item> { return v; } }
any number = 1;
try { Box<string>("a").set(number); } catch (Error e) { io.println(e.message); }
try { Box<string>("a").back([number]); } catch (Error e) { io.println(e.message); }
io.println(reflect.typeParameters(Box));
io.println(reflect.typeBindings(Box<string>("a")));
`
	const want = "type error: cannot assign int to Item (string)\nBox.back expects list<string> return, got list<int>\n[\"Item\"]\n{\"Item\": \"string\"}\n"

	ev, vm := parityOutputs(t, program)

	if ev != want || vm != want {
		t.Fatalf("evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, want)
	}
}
