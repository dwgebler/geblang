package bytecode_test

import "testing"

const serializerCyclesParitySource = `import bytes;
import io;
import msgpack;
import xml;
import yaml;

func attempt(callable run): string {
    try {
        run();
    } catch (Error e) {
        return e.message;
    }
    return "accepted";
}

list<any> items = [1];
items.push(items);
dict<string, any> config = {"a": 1};
config["self"] = config;
list<any> children = [];
dict<string, any> element = {"name": "a", "children": children};
children.push(element);
let shared = {"n": 1};

io.println(attempt(func(): void { yaml.stringify(items); }));
io.println(attempt(func(): void { msgpack.encode(config); }));
io.println(attempt(func(): void { xml.stringify(element); }));
io.println(attempt(func(): void { msgpack.decode(bytes.fromHex("ddffffffff")); }));
io.println(yaml.stringify([shared, shared]));
`

func TestSerializerCycles_MatchOnBothBackends(t *testing.T) {
	// Arrange
	want := "yaml: cyclic value\nmsgpack.encode: cyclic value\nxml: cyclic value\nmsgpack.decode: unexpected end of input\n- \"n\": 1\n- \"n\": 1\n"

	// Act
	evalOut, vmOut := parityOutputsStdlib(t, serializerCyclesParitySource)

	// Assert
	if evalOut != vmOut {
		t.Fatalf("backends differ\neval:\n%s\nvm:\n%s", evalOut, vmOut)
	}
	if evalOut != want {
		t.Fatalf("output = %q, want %q", evalOut, want)
	}
}
