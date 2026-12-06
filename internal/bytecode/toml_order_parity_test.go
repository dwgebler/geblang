package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityTOMLParseKeepsDocumentOrder(t *testing.T) {
	source := `import io;
import toml;
io.println("${toml.parse("zeta = 1\nalpha = 2\nz.y = 1\nb = 3\n[q.w]\nk = 1\n[c]\nm = {z = 1, a = 2}\n[[arr]]\nz = 1\na = 2\n")}");
let text = toml.stringify({"rows": [{"k": 1, "b": 2}, {"k": 3}], "name": "x"});
io.println("${toml.parse(text)}");
`
	want := "{\"zeta\": 1, \"alpha\": 2, \"z\": {\"y\": 1}, \"b\": 3, \"q\": {\"w\": {\"k\": 1}}, \"c\": {\"m\": {\"z\": 1, \"a\": 2}}, \"arr\": [{\"z\": 1, \"a\": 2}]}\n" +
		"{\"name\": \"x\", \"rows\": [{\"k\": 1, \"b\": 2}, {\"k\": 3}]}\n"
	for run := 0; run < 5; run++ {
		ev, vm := parityOutputsStdlib(t, source)
		if ev != want || vm != want {
			t.Fatalf("run %d: evaluator %q, vm %q, want %q", run, ev, vm, want)
		}
	}
}

func TestParityTOMLArraysOfTablesParseAs(t *testing.T) {
	dir := t.TempDir()
	module := "module tomldonor;\nimport toml;\n" + `
export class Part {
    int v = 0;
}
export class Bin {
    list<Part> parts = [];
}
export func parse(string text, any target): any {
    return toml.parseAs(text, target);
}
`
	if err := os.WriteFile(filepath.Join(dir, "tomldonor.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import toml;
import reflect;
import tomldonor;
class Leaf {
    string name = "";
}
class Shelf extends tomldonor.Bin {
    list<Leaf> items = [];
    list<list<Leaf>> rows = [];
    dict<string, list<Leaf>> byKey = {};
}
let a = Leaf();
a.name = "a";
let p = tomldonor.Part();
p.v = 9;
let s = Shelf();
s.items = [a, a];
s.rows = [[a], [a]];
s.byKey = {"k": [a]};
s.parts = [p];
let text = toml.stringify(s);
for (back in [toml.parseAs(text, Shelf), tomldonor.parse(text, Shelf)]) {
    io.println("${reflect.className(back.items[1])} ${reflect.className(back.rows[1][0])} ${reflect.className(back.byKey["k"][0])} ${reflect.className(back.parts[0])} ${back.parts[0].v}");
}
`
	line := "Leaf Leaf Leaf Part 9\n"
	want := line + line
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
