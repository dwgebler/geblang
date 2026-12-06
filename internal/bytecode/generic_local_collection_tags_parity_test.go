package bytecode_test

import (
	"os"
	"testing"
)

const genericLocalTagsMain = `import io;
import generic_local_tags_donor as donor;

class Q { func Q() {} }
class R { func R() {} }

func other(): any { return R(); }
func raw(any v): any { return v; }

func pushValue(any xs, any v): string {
    try { xs.push(v); } catch (TypeError e) { return e.message; }
    return "accepted";
}

func failure(any action): string {
    try { action(); } catch (TypeError e) { return e.message; }
    return "accepted";
}

func localList<T>(T x): any { list<T> xs = [x]; return xs; }
func array<T>(T x): any { T[] xs = [x]; return xs; }
func nested<T>(T x): any { list<list<T>> grid = [[x]]; return grid[0]; }
func dictOf<T>(T x): any { dict<string, T> d = {"a": x}; return d; }
func declared<T>(any v): any { list<T> xs = v; return xs; }
func viaClosure<T>(T x): any {
    any make = func(): any { list<T> xs = [x]; return xs; };
    return make();
}
func produce<T>(T x): generator<any> { list<T> xs = [x]; yield xs; }

class Box<T> {
    any held;
    func Box(T x) { list<T> xs = [x]; this.held = xs; }
    func wrap(T x): any { set<T> s = {x}; list<T> xs = [x]; return xs; }
    static func make<S>(S x): any { list<S> xs = [x]; return xs; }
}

any d = dictOf<Q>(Q());
list<string> results = [
    pushValue(localList<Q>(Q()), other()),
    pushValue(localList(Q()), other()),
    pushValue(array<Q>(Q()), other()),
    pushValue(nested<Q>(Q()), other()),
    failure(func(): void { d["b"] = other(); }),
    failure(func(): void { declared<Q>(raw([R()])); }),
    pushValue(viaClosure<Q>(Q()), other()),
    pushValue(Box<Q>(Q()).held, other()),
    pushValue(Box<Q>(Q()).wrap(Q()), other()),
    pushValue(Box.make<Q>(Q()), other()),
    pushValue(donor.wrap<Q>(Q()), donor.Q()),
    pushValue(donor.Holder<Q>(Q()).items(), donor.Q()),
    failure(func(): void { donor.declared<Q>(raw([donor.Q()])); })
];
for (v in produce<Q>(Q())) {
    results.push(pushValue(v, other()));
}
for (r in results) {
    io.println(r);
}
`

func TestGenericLocalCollectionTagsParity(t *testing.T) {
	donor, err := os.ReadFile("../../tests/crossmodule/generic_local_tags_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	ev, vm := parityModuleOutputs(t, map[string]string{"generic_local_tags_donor.gb": string(donor)}, genericLocalTagsMain)
	if ev != vm {
		t.Fatalf("generic local tags diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `cannot push R to list<Q>
cannot push R to list<Q>
cannot push R to list<Q>
cannot push R to list<Q>
cannot assign R to dict<string, Q>
type error: cannot assign list to list<T> (list<Q>) (element at index 0 is R)
cannot push R to list<Q>
cannot push R to list<Q>
cannot push R to list<Q>
cannot push R to list<Q>
cannot push generic_local_tags_donor.Q to list<Q>
cannot push generic_local_tags_donor.Q to list<Q>
type error: cannot assign list to list<T> (list<Q>) (element at index 0 is generic_local_tags_donor.Q)
cannot push R to list<Q>
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
