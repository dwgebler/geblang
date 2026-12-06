package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const nestedHydrationSource = `import io;
import json;
import yaml;
import xml;
import reflect;

enum Color { Red, Green }
class Leaf {
    string name = "";
    int n = 0;
}
class Box<T> {
    ?T item = null;
}
class Grid {
    dict<string, list<Leaf>> byKey = {};
    dict<string, dict<string, Leaf>> nested = {};
    dict<string, list<Color>> colors = {};
    dict<string, ?Leaf> maybe = {};
    Box<Leaf> box = Box<Leaf>();
    Box<Color> colorBox = Box<Color>();
}
class Matrix {
    list<list<Leaf>> rows = [];
    list<list<Color>> colors = [];
    list<?Leaf> holes = [];
}
func leaf(string name, int n): Leaf {
    let l = Leaf();
    l.name = name;
    l.n = n;
    return l;
}
func show(Grid g): void {
    io.println("${reflect.className(g.byKey["a"][1])} ${g.byKey["a"][1].n} ${reflect.className(g.nested["o"]["k"])} ${g.colors["c"]} ${g.maybe["none"]} ${reflect.className(g.maybe["some"])} ${reflect.className(g.box.item)} ${g.colorBox.item}");
}
let g = Grid();
g.byKey = {"a": [leaf("x", 1), leaf("y", 2)]};
dict<string, Leaf> inner = {"k": leaf("z", 3)};
g.nested = {"o": inner};
g.colors = {"c": [Color.Green]};
g.maybe = {"none": null, "some": leaf("m", 4)};
g.box.item = leaf("b", 5);
g.colorBox.item = Color.Red;
show(json.parseAs(json.stringify(g), Grid));
show(yaml.parseAs(yaml.stringify(g), Grid));
show(xml.parseAs(xml.stringify(g), Grid));
let m = Matrix();
m.rows = [[leaf("a", 1)], [leaf("b", 2)]];
m.colors = [[Color.Red, Color.Green]];
m.holes = [null, leaf("h", 7)];
let back = json.parseAs(json.stringify(m), Matrix);
io.println("${reflect.className(back.rows[1][0])} ${back.colors} ${back.holes[0]} ${reflect.className(back.holes[1])}");
try {
    json.parseAs("{\"colors\":[[\"Blue\"]]}", Matrix);
} catch (Error e) {
    io.println(e.message);
}
`

func TestParityParseAsHydratesAtDepth(t *testing.T) {
	line := "Leaf 2 Leaf [Color.Green] null Leaf Leaf Color.Red\n"
	want := line + line + line +
		"Leaf [[Color.Red, Color.Green]] null Leaf\n" +
		"deserialize Matrix: field \"colors\": Color has no case for \"Blue\"\n"
	ev, vm := parityOutputsStdlib(t, nestedHydrationSource)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityParseAsHydratesAtDepthAcrossModules(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"hydleaf.gb": "module hydleaf;\nexport class Part {\n    int v = 0;\n}\n",
		"hyddonor.gb": `module hyddonor;
import json;
import hydleaf as parts;
export enum Tone: string {
    Warm = "warm",
    Cold = "cold"
}
export class Crate<T> {
    ?T item = null;
}
export class Store {
    dict<string, list<parts.Part>> bins = {};
    dict<string, dict<string, Tone>> tones = {};
}
export func parse(string text, any target): any {
    return json.parseAs(text, target);
}
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	source := `import io;
import json;
import xml;
import reflect;
import hyddonor as donor;
from hydleaf import Part;
class Leaf {
    int n = 0;
}
class Box<T> {
    ?T item = null;
}
class Sub extends donor.Store {
    dict<string, list<Part>> own = {};
    Box<donor.Crate<Leaf>> deep = Box<donor.Crate<Leaf>>();
    Box<Part> part = Box<Part>();
}
let text = "{\"bins\":{\"b\":[{\"v\":9}]},\"own\":{\"o\":[{\"v\":2}]},\"deep\":{\"item\":{\"item\":{\"n\":5}}},\"part\":{\"item\":{\"v\":4}}}";
for (s in [json.parseAs(text, Sub), donor.parse(text, Sub)]) {
    io.println("${reflect.className(s.bins["b"][0])} ${s.bins["b"][0].v} ${reflect.className(s.own["o"][0])} ${reflect.className(s.deep.item)} ${reflect.className(s.deep.item.item)} ${s.deep.item.item.n} ${reflect.className(s.part.item)}");
}
let store = json.parseAs("{\"tones\":{\"x\":{\"y\":\"warm\"}}}", donor.Store);
io.println("${store.tones}");
let x = xml.parseAs(xml.stringify(json.parseAs(text, Sub)), Sub);
io.println("${reflect.className(x.bins["b"][0])} ${reflect.className(x.deep.item.item)} ${x.deep.item.item.n}");
`
	want := "Part 9 Part Crate Leaf 5 Part\n" +
		"Part 9 Part Crate Leaf 5 Part\n" +
		"{\"x\": {\"y\": Tone.Warm}}\n" +
		"Part Leaf 5\n"
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
