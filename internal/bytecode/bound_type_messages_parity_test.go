package bytecode_test

import (
	"os"
	"testing"
)

const boundTypeMessagesMain = `import io;
import bound_type_messages_donor as donor;

class Q { func Q() {} }

class Box<T> {
    T item;
    func Box(T item) { this.item = item; }
    func each(any v): generator<T> { yield v; }
}
class QBox extends Box<Q> { func QBox() { parent(Q()); } }

func gen<T>(any v): generator<T> { yield v; }
func local<T>(any v): void { list<T> xs = v; }
func raw(any v): any { return v; }
func drain(any g): void { for (v in g) {} }

func message(any action): string {
    try { action(); } catch (TypeError e) { return e.message; }
    return "accepted";
}

any box = Box<Q>(Q());
any sub = QBox();
any p = donor.Pair<Q>(Q());
list<string> results = [
    message(func(): void { box.item = 1; }),
    message(func(): void { sub.item = 1; }),
    message(func(): void { p.first = donor.Q(); }),
    message(func(): void { p.items = [1]; }),
    message(func(): void { drain(gen<Q>(1)); }),
    message(func(): void { drain(Box<Q>(Q()).each(1)); }),
    message(func(): void { drain(donor.produce<Q>(donor.Q())); }),
    message(func(): void { local<Q>(raw([donor.Q()])); })
];
for (r in results) {
    io.println(r);
}
`

func TestBoundTypeMessagesParity(t *testing.T) {
	donor, err := os.ReadFile("../../tests/crossmodule/bound_type_messages_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	ev, vm := parityModuleOutputs(t, map[string]string{"bound_type_messages_donor.gb": string(donor)}, boundTypeMessagesMain)
	if ev != vm {
		t.Fatalf("bound type messages diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `cannot assign int to T (Q) field Box.item
cannot assign int to T (Q) field QBox.item
cannot assign bound_type_messages_donor.Q to T (Q) field Pair.first
cannot assign list to list<T> (list<Q>) field Pair.items (element at index 0 is int)
gen expects T (Q) yield, got int
Box.each expects T (Q) yield, got int
produce expects T (Q) yield, got bound_type_messages_donor.Q
type error: cannot assign list to list<T> (list<Q>) (element at index 0 is bound_type_messages_donor.Q)
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
