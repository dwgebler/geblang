package bytecode_test

import (
	"os"
	"testing"
)

const collectionElementIdentityMain = `import io;
import collection_element_identity_donor as donor;
from collection_element_identity_donor import Q as DQ;

class Q {
    int v;
    func Q(int v) { this.v = v; }
}

class SubDQ extends DQ {
    func SubDQ(int v) { parent(v); }
}

type DA = donor.Q;

func raw(any v): any { return v; }
func isListT<T>(any v): bool { return v instanceof list<T>; }

list<DQ> tagged = [DQ(1)];
list<Q> local = [Q(1)];
set<DQ> s = {DQ(1)};
dict<string, DQ> d = {"a": DQ(1)};
list<?DQ> maybe = [DQ(1), null];
list<list<DQ>> nested = [[DQ(1)]];
list<bool> results = [
    tagged instanceof list<DQ>,
    tagged instanceof list<donor.Q>,
    tagged instanceof list<DA>,
    tagged instanceof list<Q>,
    local instanceof list<DQ>,
    raw([Q(1)]) instanceof list<DQ>,
    raw([Q(1)]) instanceof list<Q>,
    raw([DQ(1)]) instanceof list<DQ>,
    raw([DQ(1)]) instanceof list<Q>,
    raw([SubDQ(1)]) instanceof list<DA>,
    s instanceof set<Q>,
    d instanceof dict<string, DA>,
    raw({"a": DQ(1)}) instanceof dict<string, Q>,
    maybe instanceof list<?donor.Q>,
    maybe instanceof list<?Q>,
    raw([DQ(1), null]) instanceof list<?Q>,
    nested instanceof list<list<DA>>,
    raw([[DQ(1)]]) instanceof list<list<Q>>,
    raw([Q(1)]) instanceof DQ[],
    raw([Q(1)]) instanceof list<DQ> | int,
    raw([[DQ(1)], [Q(1)]]) instanceof list<list<Q | DQ>>,
    isListT<DQ>(raw([Q(1)])),
    isListT<Q>(raw([Q(1)])),
    donor.isListT<DQ>(raw([Q(1)])),
    donor.isListQ(raw([DQ(1)])),
    donor.isListQ(raw([Q(1)])),
    donor.taggedQs() instanceof list<DQ>,
    donor.taggedQs() instanceof list<Q>
];
io.println(results);
`

func TestCollectionElementIdentityParity(t *testing.T) {
	donor, err := os.ReadFile("../../tests/crossmodule/collection_element_identity_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	ev, vm := parityModuleOutputs(t, map[string]string{"collection_element_identity_donor.gb": string(donor)}, collectionElementIdentityMain)
	if ev != vm {
		t.Fatalf("collection element identity diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "[true, true, true, false, false, false, true, true, false, true, false, true, false, true, false, false, true, false, false, false, true, false, true, false, true, false, true, false]\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
