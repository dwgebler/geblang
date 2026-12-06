package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const jsonEnumDecls = `
enum Color { Red, Green }
enum Code: int {
    Ok = 200,
    Missing = 404
}
enum Status: string {
    Active = "active",
    Closed = "closed"
}
enum Shape { Circle(int), Dot }
class Item {
    Color color = Color.Green;
    Code code = Code.Ok;
    Status status = Status.Active;
    list<Color> tags = [];
    dict<string, Status> byName = {};
}
`

const jsonEnumEncode = `
io.println(json.stringify([Color.Red, Code.Missing, Status.Closed, Shape.Dot]));
io.println(json.stringify(Item(), {"indent": 1}));
io.println(yaml.stringify({"c": Code.Ok}));
io.println(toml.stringify({"s": Status.Active}));
try {
    json.stringify({"s": Shape.Circle(1)});
} catch (Error e) {
    io.println(e.message);
}
`

const jsonEnumEncodeWant = "[\"Red\",404,\"closed\",\"Dot\"]\n" +
	"{\n \"byName\": {},\n \"code\": 200,\n \"color\": \"Green\",\n \"status\": \"active\",\n \"tags\": []\n}\n" +
	"c: 200\ns = \"active\"\n" +
	"json.stringify cannot encode Shape.Circle: a variant carrying data has no serialized form\n"

func TestParityEnumVariantsEncodeInDataFormats(t *testing.T) {
	source := "import io;\nimport json;\nimport yaml;\nimport toml;\n" + jsonEnumDecls + jsonEnumEncode
	ev, vm := parityOutputsStdlib(t, source)
	if ev != jsonEnumEncodeWant || vm != jsonEnumEncodeWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, jsonEnumEncodeWant)
	}
}

const jsonEnumDecode = `
let item = json.parseAs("{\"color\":\"Red\",\"code\":404,\"status\":\"closed\",\"tags\":[\"Green\"],\"byName\":{\"a\":\"active\"}}", Item);
io.println("${item.color} ${item.code} ${item.status} ${item.tags} ${item.byName}");
let y = yaml.parseAs("color: Green\ncode: 200\n", Item);
io.println("${y.color} ${y.code}");
try {
    json.parseAs("{\"code\":500}", Item);
} catch (Error e) {
    io.println(e.message);
}
`

const jsonEnumDecodeWant = "Color.Red Code.Missing Status.Closed [Color.Green] {\"a\": Status.Active}\n" +
	"Color.Green Code.Ok\n" +
	"deserialize Item: field \"code\": Code has no case for 500\n"

func TestParityParseAsFillsEnumFields(t *testing.T) {
	source := "import io;\nimport json;\nimport yaml;\n" + jsonEnumDecls + jsonEnumDecode
	ev, vm := parityOutputsStdlib(t, source)
	if ev != jsonEnumDecodeWant || vm != jsonEnumDecodeWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, jsonEnumDecodeWant)
	}
}

func TestParityParseAsFillsEnumFieldsAcrossModules(t *testing.T) {
	dir := t.TempDir()
	module := "module enumdonor;\nimport json;\nexport" + `
enum Tone: string {
    Light = "light",
    Dark = "dark"
}
export enum Size { Small, Large }
export class Swatch {
    Tone tone = Tone.Light;
    list<Size> sizes = [];
}
export func parse(string text, any target): any {
    return json.parseAs(text, target);
}
export func encode(any value): string {
    return json.stringify(value);
}
`
	if err := os.WriteFile(filepath.Join(dir, "enumdonor.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import json;
import enumdonor;
from enumdonor import Size;
enum Local { A, B }
class Shade extends enumdonor.Swatch {
    enumdonor.Tone other = enumdonor.Tone.Dark;
    Size size = Size.Small;
    Local local = Local.A;
}
let text = "{\"tone\":\"dark\",\"sizes\":[\"Large\"],\"other\":\"light\",\"size\":\"Large\",\"local\":\"B\"}";
let a = json.parseAs(text, Shade);
io.println("${a.tone} ${a.sizes} ${a.other} ${a.size} ${a.local}");
let b = enumdonor.parse(text, Shade);
io.println("${b.tone} ${b.sizes} ${b.other} ${b.size} ${b.local}");
io.println(enumdonor.encode(b));
`
	want := "Tone.Dark [Size.Large] Tone.Light Size.Large Local.B\n" +
		"Tone.Dark [Size.Large] Tone.Light Size.Large Local.B\n" +
		"{\"local\":\"B\",\"other\":\"light\",\"size\":\"Large\",\"sizes\":[\"Large\"],\"tone\":\"dark\"}\n"
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
