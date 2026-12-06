package bytecode_test

import (
	"os"
	"testing"
)

const genericBoundTagsMain = `import io;

class Q {
    int v;
    func Q(int v) { this.v = v; }
}

class R {
    int v;
    func R(int v) { this.v = v; }
}

class Holder<T> {
    T item;
    func Holder(T item) { this.item = item; }
    func set(T item): void { this.item = item; }
}

class SubHolder<T> extends Holder<T> {
    func SubHolder(T item) { parent(item); }
}

func wrapList<T>(T x): Holder<list<T>> { return Holder<list<T>>([x]); }
func wrapDict<T>(T x): Holder<dict<string, T>> { return Holder<dict<string, T>>({"a": x}); }
func wrapSet<T>(T x): Holder<set<T>> { return Holder<set<T>>({x}); }
func wrapNested<T>(T x): Holder<list<list<T>>> { return Holder<list<list<T>>>([[x]]); }
func wrapSub<T>(T x): SubHolder<list<T>> { return SubHolder<list<T>>([x]); }

func show(any action): void {
    try {
        action();
        io.println("accepted");
    } catch (TypeError e) {
        io.println(e.message);
    }
}

any l = wrapList<Q>(Q(1));
any d = wrapDict<Q>(Q(1));
any s = wrapSet<Q>(Q(1));
any n = wrapNested<Q>(Q(1));
any inferred = wrapList(Q(1));
any direct = Holder<list<Q>>([Q(1)]);
any sub = wrapSub<Q>(Q(1));
show(func(): void { l.item.push(R(1)); });
show(func(): void { d.item["b"] = R(1); });
show(func(): void { s.item.add(R(1)); });
show(func(): void { n.item[0].push(R(1)); });
show(func(): void { n.item.push([R(1)]); });
show(func(): void { inferred.item.push(R(1)); });
show(func(): void { direct.item.push(R(1)); });
show(func(): void { direct.set([Q(2)]); direct.item.push(R(1)); });
show(func(): void { sub.item.push(R(1)); });
show(func(): void { l.item.push(Q(2)); });
`

func TestGenericBoundCollectionTagsParity(t *testing.T) {
	ev, vm := parityOutputs(t, genericBoundTagsMain)
	if ev != vm {
		t.Fatalf("bound collection tags diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `cannot push R to list<Q>
cannot assign R to dict<string, Q>
cannot add R to set<Q>
cannot push R to list<Q>
cannot push list to list<list<Q>>
cannot push R to list<Q>
cannot push R to list<Q>
cannot push R to list<Q>
cannot push R to list<Q>
accepted
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

const genericBoundTagsCrossMain = `import io;
import generic_bound_tags_donor as donor;

class Q {
    int v;
    func Q(int v) { this.v = v; }
}

class LocalHolder<T> extends donor.Holder<T> {
    func LocalHolder(T item) { parent(item); }
}

func show(any action): void {
    try {
        action();
        io.println("accepted");
    } catch (TypeError e) {
        io.println(e.message);
    }
}

any l = donor.wrapList<Q>(Q(1));
any d = donor.wrapDict<Q>(Q(1));
any s = donor.wrapSet<Q>(Q(1));
any direct = donor.Holder<list<Q>>([Q(1)]);
any local = LocalHolder<list<Q>>([Q(1)]);
any own = donor.wrapList<donor.Q>(donor.Q(1));
show(func(): void { l.item.push(donor.Q(1)); });
show(func(): void { d.item["b"] = donor.Q(1); });
show(func(): void { s.item.add(donor.Q(1)); });
show(func(): void { direct.item.push(donor.Q(1)); });
show(func(): void { local.item.push(donor.Q(1)); });
show(func(): void { own.item.push(Q(1)); });
show(func(): void { l.item.push(Q(2)); });
`

func TestGenericBoundCollectionTagsCrossModuleParity(t *testing.T) {
	donor, err := os.ReadFile("../../tests/crossmodule/generic_bound_tags_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	ev, vm := parityModuleOutputs(t, map[string]string{"generic_bound_tags_donor.gb": string(donor)}, genericBoundTagsCrossMain)
	if ev != vm {
		t.Fatalf("cross-module bound collection tags diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `cannot push generic_bound_tags_donor.Q to list<Q>
cannot assign generic_bound_tags_donor.Q to dict<string, Q>
cannot add generic_bound_tags_donor.Q to set<Q>
cannot push generic_bound_tags_donor.Q to list<Q>
cannot push generic_bound_tags_donor.Q to list<Q>
cannot push Q to list<generic_bound_tags_donor.Q>
accepted
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
