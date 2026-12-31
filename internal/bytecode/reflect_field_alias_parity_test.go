package bytecode_test

import (
	"os"
	"testing"
)

const fieldAliasProbe = `import field_alias_donor as donor;
import field_alias_inner as inner;
import io;
import json;
import reflect;
type Own = inner.Address;
class Holder extends donor.Base {
    ?donor.Place one = null;
    ?Own own = null;
    list<donor.Place> many = [];
    donor.Places places = [];
}
for (f in reflect.fields(Holder, inherited: true)) {
    io.println("${f["name"]} ${f["type"]} ${f["class"] == inner.Address} ${f["elementClass"] == inner.Address}");
}
let h = json.parseAs("{\"one\": {\"city\": \"a\"}, \"own\": {\"city\": \"b\"}, \"home\": {\"city\": \"c\"}, \"many\": [{\"city\": \"d\"}], \"places\": [{\"city\": \"e\"}]}", Holder);
io.println(h.one.city + h.own.city + h.home.city + h.many[0].city + h.places[0].city);
class Taken implements donor.HasOwn { }
class SubTaken extends Taken { }
for (cls in [Taken, SubTaken, donor.Implementer]) {
    for (f in reflect.fields(cls, inherited: true)) {
        io.println("${f["name"]} ${f["type"]} ${f["nullable"]} ${f["class"]} ${f["elementClass"]}");
    }
    let t = json.parseAs("{\"own\": {\"a\": \"1\"}, \"many\": [{\"a\": \"2\"}], \"tier\": \"pro\"}", cls);
    io.println("${t.own.a} ${t.many[0].a} ${t.tier.value} ${t.place}");
    for (source in ["{}", "{\"many\": [5]}", "{\"many\": [], \"hidden\": 5}"]) {
        try {
            io.println(json.stringify(json.parseAs(source, cls)));
        } catch (Error e) {
            io.println(e.message);
        }
    }
}
try {
    json.parseAs("{\"one\": 5}", Holder);
} catch (Error e) {
    io.println(e.message);
}
`

const fieldAliasWant = `many list<donor.Place> false true
one ?donor.Place true false
own ?Own true false
places donor.Places false true
home ?Place true false
abcde
hidden ?Hidden true <class Own> null
many list<Own> false null <class Own>
own ?Own true <class Own> null
place ?Place true <class Address> null
tier ?Tier true null null
1 2 pro null
Taken.many is required
cannot assign list to list<Own> field Taken.many (element at index 0 is int)
cannot assign int to ?Own field Taken.hidden
hidden ?Hidden true <class Own> null
many list<Own> false null <class Own>
own ?Own true <class Own> null
place ?Place true <class Address> null
tier ?Tier true null null
1 2 pro null
SubTaken.many is required
cannot assign list to list<Own> field SubTaken.many (element at index 0 is int)
cannot assign int to ?Own field SubTaken.hidden
hidden ?Hidden true <class Own> null
many list<Own> false null <class Own>
own ?Own true <class Own> null
place ?Place true <class Address> null
tier ?Tier true null null
1 2 pro null
Implementer.many is required
cannot assign list to list<Own> field Implementer.many (element at index 0 is int)
cannot assign int to ?Own field Implementer.hidden
cannot assign int to ?field_alias_inner.Address field Holder.one
`

func TestParityFieldTypedThroughAlias(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"field_alias_donor", "field_alias_inner"} {
		source, err := os.ReadFile("../../tests/reflect/" + name + ".gb")
		if err != nil {
			t.Fatal(err)
		}
		writeModule(t, dir, name, string(source))
	}
	ev, vm := parityOutputsModulesDir(t, dir, fieldAliasProbe)
	if ev != fieldAliasWant || vm != fieldAliasWant {
		t.Fatalf("evaluator:\n%s\nVM:\n%s\nwant:\n%s", ev, vm, fieldAliasWant)
	}
}
