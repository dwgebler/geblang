package bytecode_test

import (
	"os"
	"testing"
)

const instanceofBindingMain = `import io;
import instanceof_binding_donor as donor;
from instanceof_binding_donor import Q as DQ;

class Q {
    int v;
    func Q(int v) { this.v = v; }
}

class SubDQ extends donor.Q {
    func SubDQ(int v) { parent(v); }
}

enum Color { Red, Green }

type QAlias = Q;

func isT<T>(any v): bool { return v instanceof T; }
func isListT<T>(any v): bool { return v instanceof list<T>; }

list<bool> results = [
    isT<Q>(Q(1)),
    isT<QAlias>(Q(1)),
    isT<Q>(donor.Q(1)),
    isT<DQ>(donor.Q(1)),
    isT<donor.Q>(SubDQ(1)),
    isT<DQ>(Q(1)),
    isT<donor.Shape>(donor.Q(1)),
    isT<Color>(Color.Red),
    isT<Color>(donor.Color.Red),
    isListT<Q>([Q(1)]),
    isListT<Q>([donor.Q(1)]),
    donor.isT<Q>(Q(1)),
    donor.isT<Q>(donor.Q(1)),
    donor.isT<DQ>(donor.Q(1)),
    donor.isT<donor.Color>(Color.Red),
    donor.isNullableT<Q>(null),
    donor.isTOrInt<Q>(3),
    donor.isTOrInt<Q>(donor.Q(1)),
    donor.isListT<Q>([Q(1)]),
    donor.isListT<Q>([donor.Q(1)]),
    donor.isListT<DQ>([donor.Q(1)]),
    donor.isArrayT<Q>([donor.Q(1)]),
    donor.isDictT<Q>({"a": Q(1)}),
    donor.isDictT<Q>({"a": donor.Q(1)}),
    donor.isListT<list<Q>>([[donor.Q(1)]]),
    donor.Checker<Q>().accepts(Q(1)),
    donor.Checker<Q>().accepts(donor.Q(1)),
    donor.Checker<Q>().acceptsList([donor.Q(1)]),
    donor.Checker<DQ>().accepts(donor.Q(1))
];
io.println(results);
`

func TestInstanceofBindingIdentityParity(t *testing.T) {
	donor, err := os.ReadFile("../../tests/crossmodule/instanceof_binding_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	ev, vm := parityModuleOutputs(t, map[string]string{"instanceof_binding_donor.gb": string(donor)}, instanceofBindingMain)
	if ev != vm {
		t.Fatalf("instanceof T diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "[true, true, false, true, true, false, true, true, false, true, false, true, false, true, false, true, true, false, true, false, true, false, true, false, false, true, false, false, true]\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
