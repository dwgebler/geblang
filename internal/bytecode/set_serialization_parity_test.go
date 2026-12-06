package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParitySetsSerializeAndParseBack(t *testing.T) {
	source := `import io;
import json;
import yaml;
import toml;
import xml;
import reflect;
enum Color { Red, Green }
class Leaf {
    string name = "";
}
class Tags {
    set<int> ids = [] as set;
    set<Color> colors = [] as set;
    set<decimal> amounts = [] as set;
    dict<string, set<int>> byKey = {};
    set<Leaf> leaves = [] as set;
}
class Maybe {
    ?set<string> maybe = null;
}
let l = Leaf();
l.name = "x";
let t = Tags();
t.ids = [3, 1, 2] as set;
t.colors = [Color.Green] as set;
t.amounts = [1.5] as set;
t.byKey = {"k": [9, 8] as set};
t.leaves = [l] as set;
io.println(json.stringify(t));
io.println(json.stringify([2, 1] as set, {"indent": 1}));
io.println(yaml.stringify({"s": [2, 1] as set}));
io.println(toml.stringify({"s": [2, 1] as set}));
func show(Tags r): void {
    io.println("${r.ids} ${r.colors} ${r.amounts} ${typeof(r.amounts.toList()[0])} ${r.byKey} ${reflect.className(r.leaves.toList()[0])}");
}
show(json.parseAs(json.stringify(t), Tags));
show(yaml.parseAs(yaml.stringify(t), Tags));
show(toml.parseAs(toml.stringify(t), Tags));
show(xml.parseAs(xml.stringify(t), Tags));
io.println("${json.parseAs("{\"maybe\":null}", Maybe).maybe} ${json.parseAs("{\"maybe\":[\"b\",\"a\"]}", Maybe).maybe}");
`
	line := "set{1, 2, 3} set{Color.Green} set{1.5} decimal {\"k\": set{8, 9}} Leaf\n"
	want := "{\"amounts\":[1.5],\"byKey\":{\"k\":[8,9]},\"colors\":[\"Green\"],\"ids\":[1,2,3],\"leaves\":[{\"name\":\"x\"}]}\n" +
		"[\n 1,\n 2\n]\n" +
		"s:\n    - 1\n    - 2\n" +
		"s = [1, 2]\n" +
		line + line + line + line +
		"null set{\"a\", \"b\"}\n"
	ev, vm := parityOutputsStdlib(t, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParitySetFieldsAcrossModules(t *testing.T) {
	dir := t.TempDir()
	module := "module setdonor;\nimport json;\n" + `
export enum Size { Small, Large }
export class Part {
    int v = 0;
}
export class Bag {
    set<Size> sizes = [] as set;
}
export class Crate {
    set<Part> parts = [] as set;
}
export func parse(string text, any target): any {
    return json.parseAs(text, target);
}
`
	if err := os.WriteFile(filepath.Join(dir, "setdonor.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import json;
import reflect;
import setdonor;
class Sub extends setdonor.Crate {
    set<int> extra = [] as set;
}
let text = "{\"parts\":[{\"v\":3}],\"extra\":[2,1,2]}";
for (s in [json.parseAs(text, Sub), setdonor.parse(text, Sub)]) {
    io.println("${reflect.className(s.parts.toList()[0])} ${s.parts.toList()[0].v} ${s.extra} ${json.stringify(s)}");
}
for (b in [json.parseAs("{\"sizes\":[\"Large\"]}", setdonor.Bag), setdonor.parse("{\"sizes\":[\"Large\"]}", setdonor.Bag)]) {
    io.println("${b.sizes}");
}
`
	line := "Part 3 set{1, 2} {\"extra\":[1,2],\"parts\":[{\"v\":3}]}\n"
	want := line + line + "set{Size.Large}\nset{Size.Large}\n"
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
