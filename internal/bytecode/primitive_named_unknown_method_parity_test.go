package bytecode_test

import "testing"

const primitiveNamedUnknownMethodProgram = `import io;
import bytes;
func side(string tag): int {
    io.println("eval ${tag}");
    return 1;
}
func run(string label, func(): void body): void {
    try {
        body();
        io.println("${label}: no error");
    } catch (RuntimeError e) {
        io.println("${label}: ${e.message}");
    }
}
dict<string, any> cases = {
    "string": "abc",
    "list": [1],
    "dict": {"a": 1},
    "set": {1, 2},
    "int": 3,
    "big int": 99999999999999999999999,
    "decimal": 1.5,
    "float": 1.5f,
    "bool": true,
    "bytes": bytes.fromString("ab"),
    "range": 0..3,
    "Type": typeof(1),
    "null": null
};
for (string label in cases.keys()) {
    any value = cases[label];
    run("${label} positional", func(): void { value.nosuch(side("p")); });
    run("${label} named", func(): void { value.nosuch(side("x"), b: side("y")); });
}
`

func TestNamedUnknownMethodOnPrimitiveIsUnknownMethodParity(t *testing.T) {
	ev, vm := parityOutputs(t, primitiveNamedUnknownMethodProgram)
	want := ""
	for _, c := range [][2]string{
		{"string", "unknown method string.nosuch"},
		{"list", "unknown method list.nosuch"},
		{"dict", "unknown method dict.nosuch"},
		{"set", "unknown method set.nosuch"},
		{"int", "unknown method int.nosuch"},
		{"big int", "unknown method int.nosuch"},
		{"decimal", "unknown method decimal.nosuch"},
		{"float", "unknown method float.nosuch"},
		{"bool", "unknown method bool.nosuch"},
		{"bytes", "unknown method bytes.nosuch"},
		{"range", "unknown method range.nosuch"},
		{"Type", "unknown method Type.nosuch"},
		{"null", "cannot call method nosuch on null"},
	} {
		want += "eval p\n" + c[0] + " positional: " + c[1] + "\n"
		want += "eval x\neval y\n" + c[0] + " named: " + c[1] + "\n"
	}
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}
