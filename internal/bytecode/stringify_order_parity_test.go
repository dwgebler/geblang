package bytecode_test

import "testing"

func TestParityStringifyKeyOrderAndIndent(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import json;
import yaml;
import toml;
class Box { dict<string, any> inner = {"z": 1, "a": 2}; }
let d = {"b": 1, "a": {"d": 2, "c": 3}};
io.println(json.stringify(d));
io.println(json.stringify(d, {"sortKeys": true}));
io.println(json.stringify(Box()));
io.println(json.stringify({"k": [1]}, {"indent": 1}));
io.println(yaml.stringify(d));
io.println(toml.stringify(d, {"sortKeys": true}));
`)
	want := "{\"b\":1,\"a\":{\"d\":2,\"c\":3}}\n{\"a\":{\"c\":3,\"d\":2},\"b\":1}\n{\"inner\":{\"z\":1,\"a\":2}}\n{\n \"k\": [\n  1\n ]\n}\nb: 1\na:\n    d: 2\n    c: 3\nb = 1\n\n[a]\n  c = 3\n  d = 2\n"
	if ev != want || vm != want {
		t.Fatalf("stringify order:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
