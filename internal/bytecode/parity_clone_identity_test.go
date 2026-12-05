package bytecode_test

import (
	"os"
	"testing"
)

const cloneIdentityLocalSource = `import io; import reflect; import clone; import store;
class Address { static int created = 0; string s = ""; }
class Entity { ?Address address = null; }
class Customer extends Entity { list<Address> history = []; }
let e = Entity(); e.address = Address();
let c = clone.deep(e);
io.println(reflect.class(c) == Entity);
io.println(reflect.class(c.address) == Address);
io.println(c.address instanceof Address);
io.println(reflect.class(clone.deep(Address())) == Address);
let sub = Customer(); sub.history.push(Address());
let sc = clone.deep(sub);
io.println(reflect.class(sc) == Customer);
io.println(reflect.parentClass(reflect.class(sc)) == Entity);
io.println(reflect.class(sc.history[0]) == Address);
let st = store.Store();
st.set("v", [sub, {"e": e}]);
let got = st.get("v");
io.println(reflect.class(got[0]) == Customer);
io.println(reflect.class(got[1]["e"].address) == Address);
st.set("cls", Address);
io.println(st.get("cls") == Address);
let k = clone.deep(Address);
k.created = 3;
io.println(Address.created);
`

func TestParityCloneKeepsClassIdentity(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, cloneIdentityLocalSource)
	want := "true\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\n3\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q; VM %q; want %q", ev, vm, want)
	}
}

const cloneIdentityModulesSource = `import io; import reflect; import clone; import store;
import clone_identity_donor as donor;
let c = donor.Customer(); c.address = donor.Address(); c.history.push(donor.Address());
let st = store.Store();
st.set("c", c);
for (copy in [clone.deep(c), st.get("c")]) {
    io.println(reflect.class(copy) == donor.Customer);
    io.println(reflect.parentClass(reflect.class(copy)) == donor.Entity);
    io.println(reflect.class(copy.address) == donor.Address);
    io.println(reflect.class(copy.history[0]) == donor.Address);
    io.println(copy instanceof donor.Named);
}
let e = clone.deep(donor.Entity());
io.println(reflect.class(e) == donor.Entity);
io.println(clone.deep(donor.Address) == donor.Address);
`

func TestParityCloneKeepsCrossModuleClassIdentity(t *testing.T) {
	donor, err := os.ReadFile("../../tests/reflect/clone_identity_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeModule(t, dir, "clone_identity_donor", string(donor))
	ev, vm := parityOutputsModulesDir(t, dir, cloneIdentityModulesSource)
	want := ""
	for i := 0; i < 12; i++ {
		want += "true\n"
	}
	if ev != want || vm != want {
		t.Fatalf("evaluator %q; VM %q; want %q", ev, vm, want)
	}
}
