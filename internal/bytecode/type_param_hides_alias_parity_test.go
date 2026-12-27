package bytecode_test

import "testing"

func TestTypeParameterWinsOverAliasOfTheSameNameParity(t *testing.T) {
	library := map[string]string{
		"names.gb": `module names;
export class Tag { string s; func Tag(string s) { this.s = s; } func __string(): string { return "tag " + this.s; } }
export interface Named { func name(): string; }
export type Item = Tag;
export type Rule = Named;
export type Key = int;
export func own<Key>(Key v): list<Key> { return [v]; }
export Key three = 3;
`,
	}
	cases := []struct{ name, program, want string }{
		{"function", `import io; type Item = int;
func wrap<Item>(Item v): list<Item> { list<Item> out = [v]; return out; }
Item n = 3;
io.println("${wrap("a")} ${wrap(n)} ${n}");`, "[\"a\"] [3] 3\n"},
		{"alias declared below", `import io;
func same<Item>(Item v): Item { return v; }
type Item = int;
Item n = 4;
io.println("${same("a")} ${n}");`, "a 4\n"},
		{"class and its methods", `import io; type Item = int;
class Box<Item> { Item v; func Box(Item v) { this.v = v; } func get(): Item { return this.v; } func all(): list<Item> { return [this.v]; } }
class Sub extends Box<string> { func Sub() { parent("s"); } }
Item n = 5;
io.println("${Box("b").get()} ${Sub().all()} ${n}");`, "b [\"s\"] 5\n"},
		{"method", `import io; type Item = int;
class Kit { func one<Item>(Item v): Item { return v; } static func two<Item>(Item v): Item { return v; } func plain(Item v): Item { return v + 1; } }
io.println("${Kit().one("m")} ${Kit.two("s")} ${Kit().plain(1)}");`, "m s 2\n"},
		{"interface", `import io; type Item = int;
interface Source<Item> { func next(): Item; }
class Words implements Source<string> { func next(): string { return "w"; } }
Source<string> s = Words();
io.println(s.next());`, "w\n"},
		{"nested generic functions", `import io; type Item = int; type Other = int;
func outer<Item>(Item v): string {
    func inner<Other>(Item a, Other b): string { list<Other> l = [b]; Item same = a; return "${same}${l}"; }
    return inner(v, "x");
}
io.println(outer("o"));`, "o[\"x\"]\n"},
		{"explicit type argument outside", `import io; type Item = int;
func zero<T>(any v): T { return v as T; }
func same<Item>(Item v): Item { return zero<Item>(v); }
io.println("${zero<Item>("12") + 1} ${same<string>("a")}");`, "13 a\n"},
		{"the parameter as a value", `import io; type Item = int;
func kind<Item>(Item v): string { return "${Item.type} ${v instanceof Item}"; }
io.println("${kind("a")} ${Item.type}");`, "string true int\n"},
		{"from-imported alias", `import io; from names import Item;
func same<Item>(Item v): Item { return v; }
Item t = Item("t");
io.println("${same("a")} ${same(t)} ${t instanceof Item}");`, "a tag t true\n"},
		{"bound that is an imported alias", `import io; from names import Rule; from names import Item;
class Dog implements Rule { func name(): string { return "dog"; } }
func call<Item implements Rule>(Item v): string { return v.name(); }
func bad(any v): string { try { return call(v); } catch (TypeError e) { return e.message; } }
io.println(call(Dog())); io.println(bad(1));`, "dog\ntype int does not satisfy constraint Rule for type parameter Item\n"},
		{"exported alias still exported", `import io; import names;
names.Key k = names.three;
io.println("${names.own("a")} ${k}");`, "[\"a\"] 3\n"},
		{"different letter case", `import io; type item = int;
func same<Item>(Item v): Item { return v; }
item n = 6;
io.println("${same("a")} ${n}");`, "a 6\n"},
		{"names in reflection and messages", `import io; import reflect; type Item = int;
class Row { Item n = 1; list<Item> l = []; }
enum Mark { Of(Item) }
func same<Item>(Item v): Item { return v; }
list<string> types = [];
for (any f in reflect.fields(Row)) { types.push(f["type"]); }
io.println("${types} ${reflect.enumCases(Mark)[0]["fields"]} ${same("a")}");`, "[\"list<Item>\", \"Item\"] [\"Item\"] a\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			evaluated, compiled := parityModuleOutputs(t, library, tc.program)
			if evaluated != tc.want {
				t.Errorf("evaluator = %q, want %q", evaluated, tc.want)
			}
			if compiled != tc.want {
				t.Errorf("VM = %q, want %q", compiled, tc.want)
			}
		})
	}
}
