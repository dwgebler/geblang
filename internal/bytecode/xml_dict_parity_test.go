package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const xmlDictDecls = `
enum Color { Red, Green }
enum Level: int {
    Low = 1,
    High = 2
}
class Leaf {
    string name = "";
    int n = 0;
}
class Holder {
    dict<string, string> empty = {};
    dict<string, int> ints = {};
    dict<string, float> floats = {};
    dict<string, bool> flags = {};
    dict<string, decimal> amounts = {};
    dict<string, dict<string, int>> nested = {};
    dict<string, Leaf> leaves = {};
    dict<string, Color> colors = {};
    dict<string, Level> levels = {};
    dict<string, list<int>> lists = {};
    dict<string, any> loose = {};
    list<int> one = [];
    list<dict<string, int>> rows = [];
    ?dict<string, int> maybe = null;
    ?Leaf absent = null;
}
class Built {
    dict<string, int> scores;
    list<int> ids;
    func Built(dict<string, int> scores, list<int> ids) {
        this.scores = scores;
        this.ids = ids;
    }
}
`

const xmlDictRun = `
let empty = xml.parseAs(xml.stringify(Holder()), Holder);
io.println("${empty.empty} ${empty.ints} ${empty.maybe} ${empty.absent}");
let h = Holder();
let l = Leaf();
l.n = 3;
h.ints = {"a": 1, "b": -2};
h.floats = {"f": 1.5 as float};
h.flags = {"t": true};
h.amounts = {"x": 1.25};
h.nested = {"a": {"x": 1}, "b": {}};
h.leaves = {"p": l};
h.colors = {"c": Color.Green};
h.levels = {"l": Level.High};
h.lists = {"two": [1, 2], "single": [3]};
h.loose = {"s": "x", "d": {"k": "v"}};
h.one = [7];
h.rows = [{"a": 1}];
h.maybe = {"m": 5};
let text = xml.stringify(h);
let back = xml.parseAs(text, Holder);
io.println("${back.ints} ${back.floats} ${back.flags} ${back.amounts} ${back.nested}");
io.println("${back.leaves["p"] instanceof Leaf} ${back.leaves["p"].n} ${back.colors} ${back.levels}");
io.println("${back.lists} ${back.loose} ${back.one} ${back.rows} ${back.maybe}");
io.println(xml.stringify(back) == text);
let b = xml.parseAs(xml.stringify(Built({"a": 1}, [5])), Built);
io.println("${b.scores} ${b.ids}");
try {
    xml.parseAs("<Holder><ints><a>x</a></ints></Holder>", Holder);
} catch (Error e) {
    io.println(e.message);
}
`

const xmlDictWant = "{} {} null null\n" +
	"{\"a\": 1, \"b\": -2} {\"f\": 1.5} {\"t\": true} {\"x\": 1.25} {\"a\": {\"x\": 1}, \"b\": {}}\n" +
	"true 3 {\"c\": Color.Green} {\"l\": Level.High}\n" +
	"{\"two\": [1, 2], \"single\": [3]} {\"s\": \"x\", \"d\": {\"k\": \"v\"}} [7] [{\"a\": 1}] {\"m\": 5}\n" +
	"true\n" +
	"{\"a\": 1} [5]\n" +
	"xml.parseAs: field ints expects int, got \"x\"\n"

func TestParityXMLParseAsReadsDictFields(t *testing.T) {
	source := "import io;\nimport xml;\n" + xmlDictDecls + xmlDictRun
	ev, vm := parityOutputsStdlib(t, source)
	if ev != xmlDictWant || vm != xmlDictWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, xmlDictWant)
	}
}

func TestParityParseAsDictOfClassAcrossModules(t *testing.T) {
	dir := t.TempDir()
	module := `module xmldonor;
import xml;
export class Leaf {
    string name = "";
    int n = 0;
}
export class Base {
    string id = "";
    dict<string, Leaf> owned = {};
}
export func parse(string text, any target): any {
    return xml.parseAs(text, target);
}
`
	if err := os.WriteFile(filepath.Join(dir, "xmldonor.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import json;
import yaml;
import xml;
import xmldonor;
class Leaf {
    string label = "";
}
class Sub extends xmldonor.Base {
    dict<string, xmldonor.Leaf> more = {};
}
let leaf = xmldonor.Leaf();
leaf.n = 4;
let s = Sub();
s.id = "s1";
s.owned = {"o": leaf};
s.more = {"m": leaf};
let parsed = [
    xml.parseAs(xml.stringify(s), Sub),
    xmldonor.parse(xml.stringify(s), Sub),
    json.parseAs(json.stringify(s), Sub),
    yaml.parseAs(yaml.stringify(s), Sub)
];
for (p in parsed) {
    io.println("${p.id} ${p.owned["o"] instanceof xmldonor.Leaf} ${p.more["m"] instanceof xmldonor.Leaf} ${p.more["m"].n}");
}
`
	want := "s1 true true 4\ns1 true true 4\ns1 true true 4\ns1 true true 4\n"
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityXMLParseAsFieldOrderIsBackendNeutral(t *testing.T) {
	source := `import io;
import xml;
class Pair {
    int zeta = 0;
    int alpha = 0;
}
try {
    xml.parseAs("<Pair><zeta>z</zeta><alpha>a</alpha></Pair>", Pair);
} catch (Error e) {
    io.println(e.message);
}
`
	want := "xml.parseAs: field alpha expects int, got \"a\"\n"
	ev, vm := parityOutputsStdlib(t, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
