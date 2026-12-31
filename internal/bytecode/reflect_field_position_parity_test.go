package bytecode_test

import (
	"os"
	"testing"
)

const fieldPositionProbe = `import io;
import reflect;
import field_position_iface_donor as donor;
from field_position_iface_donor import Address as Place;

class Address { string line = ""; }
class Order extends donor.Base {
    string name = "";
    ?donor.Crate<Address> crate = null;
    donor.Pair<string, Place> pair = donor.Pair<string, Place>();
    list<Address> lines = [];
}
interface Named { string title; string label; }
class Mixed implements donor.Stamped, Named { string own; string body; }

func show(any entry): string {
    let args = entry.contains("typeArguments") ? entry["typeArguments"] as list<any> : [];
    return args.map(func(any c): string { return c == null ? "null" : reflect.className(c); }).join(",");
}

for (cls in [Order, Mixed, donor.Pair]) {
    for (f in reflect.fields(cls, inherited: true)) {
        io.println("${f["name"]} ${f["position"]} [${show(f)}]");
    }
}
func submit(donor.Crate<Address> mine, donor.Pair<list<Address>, Place> pair, int n): donor.Crate<Place> { return donor.Crate<Place>(); }
for (p in reflect.parameters(submit)) {
    io.println("${p["name"]} [${show(p)}]");
}
io.println(show(reflect.returnClass(donor.take)));
`

const fieldPositionWant = `crate 1 [Address]
lines 3 []
name 0 []
pair 2 [null,Address]
alpha 1 []
zeta 0 []
author 3 []
body 1 []
label 5 []
own 0 []
title 4 []
zoned 2 []
left 0 []
right 1 []
mine [Address]
pair [null,Address]
n []
Address
`

func TestParityReflectFieldPositionAndTypeArguments(t *testing.T) {
	donor, err := os.ReadFile("../../tests/reflect/field_position_iface_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeModule(t, dir, "field_position_iface_donor", string(donor))
	ev, vm := parityOutputsModulesDir(t, dir, fieldPositionProbe)
	if ev != fieldPositionWant || vm != fieldPositionWant {
		t.Fatalf("evaluator:\n%s\nVM:\n%s\nwant:\n%s", ev, vm, fieldPositionWant)
	}
}
