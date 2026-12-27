package bytecode_test

import (
	"strings"
	"testing"
)

const itemDecoratorCode = `
func show(any v): string {
    if (v instanceof list) { return "[" + (v as list<any>).map(func(any x): string { return show(x); }).join(" ") + "]"; }
    if (v instanceof callable) { return v(null); }
    if (v instanceof dict) { return "{" + show((v as dict<string, any>)["a"]) + "}"; }
    return "${v}";
}
func tag(callable f, any c, any more = null): callable { io.println("tag ${show(c)} ${show(more)}"); return f; }
@tag(Item) func free<Item>(Item v): string { return "${Item}"; }
@Meta(Item)
class Row<Item> {
    @Meta([Item, {"a": Item}]) any held = 1;
    @Meta(func(?Item v): string { list<Item> none = []; return "${Item} ${none instanceof list<Item>} ${none instanceof list<int>}"; }) any made = 1;
    @Meta(func(any v): string { func inner<Item>(Item w): string { return "${Item}"; } return inner(4); }) any deep = 1;
    @tag(Item) func Row() { }
    @tag(more: [Item], c: {"a": Item}) func kind(@Meta(Item) Item v): string { return "${Item} ${v instanceof Item}"; }
    @tag(Item) static func fixed(any v): any { return v; }
    @tag(Item) func own<Item>(Item v): string { return "${Item}"; }
}
class Sub extends Row<int> { }
enum Mode { On; @tag(Item) func set<Item>(Item v): string { return "${Item}"; } }
io.println(free(1));
io.println(Row<string>().kind("s"));
io.println(Sub().kind(2));
io.println(Row<int>().own(true));
io.println(Row.fixed(3));
io.println(Mode.On.set(1));
io.println(show(reflect.decorators(Row)[0]["args"]));
io.println(show(reflect.fields(Row)[0]["decorators"][0]["args"]));
io.println(show(reflect.fields(Row)[1]["decorators"][0]["args"]));
io.println(show(reflect.fields(Row)[2]["decorators"][0]["args"]));
io.println(show(reflect.parameters(Row<int>().kind)[0]["decorators"][0]["args"]));
`

func TestTypeParameterHidesType_ADecoratorMeansTheType(t *testing.T) {
	const lib = "module lib;\nexport class Item { }\nexport enum Colour { Red; }\nexport interface Named { }\n"
	cases := []struct{ name, declares, shown string }{
		{"class", "class Item { }", "<class Item>"},
		{"interface", "interface Item { }", "<interface Item>"},
		{"enum", "enum Item { One; }", "<enum Item>"},
		{"imported class", "from lib import Item;", "<class Item>"},
		{"imported enum", "from lib import Colour as Item;", "<enum Colour>"},
		{"imported interface", "from lib import Named as Item;", "<interface Named>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			program := "import io;\nimport reflect;\n" + tc.declares + itemDecoratorCode
			want := strings.ReplaceAll(`tag <T> null
tag <T> null
tag {<T>} [<T>]
tag <T> null
tag <T> null
tag <T> null
int
string true
int true
bool
3
int
[<T>]
[int]
[[<T> {<T>}]]
[<T> true false]
[<T>]
`, "<T>", tc.shown)

			ev, vm := parityModuleOutputs(t, map[string]string{"lib.gb": lib}, program)

			if ev != want || vm != want {
				t.Fatalf("evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, want)
			}
		})
	}
}

func TestTypeParameterHidesType_ALambdaParameterOfThatNameIsItsOwn(t *testing.T) {
	const program = `
import io;
class Item { }
class Other { }
func outer<Item>(Item v): string {
    let twice = func(int Item): int { return Item * 2; };
    func inner(int Item): int { return Item * 3; }
    return "${twice(2)} ${inner(2)} ${Item}";
}
func bound<Item>(Item v): string { for (Item in [4]) { return "${Item}"; } return ""; }
io.println(outer(Other()));
io.println(bound(Other()));
`
	const want = "4 6 <class Other>\n4\n"

	ev, vm := parityOutputs(t, program)

	if ev != want || vm != want {
		t.Fatalf("evaluator\n%s\nvm\n%s\nwant\n%s", ev, vm, want)
	}
}
