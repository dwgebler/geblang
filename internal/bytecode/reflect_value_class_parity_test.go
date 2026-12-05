package bytecode_test

import (
	"os"
	"strings"
	"testing"
)

const valueClassProbe = `import io;
import reflect;
import value_class_donor as donor;

class Local { string label = ""; }
class Holder {
    dict<string, Local> local = {};
    ?dict<int, donor.Address> remote = null;
    dict<string, list<Local>> nested = {};
    list<Local> items = [];
}
class Child extends Holder { dict<string, Local> own = {}; }

func show(any cls): string {
    return cls == null ? "null" : reflect.className(cls);
}

func keyed(dict<string, Local> values, int plain): dict<string, donor.Address> { return {}; }

for (entry in reflect.fields(Child, inherited: true)) {
    let field = entry as dict<string, any>;
    io.println("${field["name"]} ${show(field["valueClass"])} ${show(field["elementClass"])}");
}
for (entry in reflect.fields(donor.Book)) {
    io.println("book ${show((entry as dict<string, any>)["valueClass"])}");
}
for (entry in reflect.parameters(keyed) as list<any>) {
    io.println("param ${show((entry as dict<string, any>)["valueClass"])}");
}
io.println("return ${show((reflect.returnClass(keyed) as dict<string, any>)["valueClass"])}");
io.println("imported return ${show((reflect.returnClass(donor.byCode) as dict<string, any>)["valueClass"])}");
`

func TestParityReflectDictValueClass(t *testing.T) {
	donor, err := os.ReadFile("../../tests/reflect/value_class_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeModule(t, dir, "value_class_donor", string(donor))
	ev, vm := parityOutputsModulesDir(t, dir, valueClassProbe)
	if ev != vm {
		t.Fatalf("evaluator:\n%s\nVM:\n%s", ev, vm)
	}
	for _, want := range []string{"own Local null\n", "local Local null\n", "remote Address null\n", "nested null null\n", "items null Local\n", "book Address\n", "param Local\nparam null\n", "return Address\n", "imported return Address\n"} {
		if !strings.Contains(vm, want) {
			t.Fatalf("missing %q in:\n%s", want, vm)
		}
	}
}
