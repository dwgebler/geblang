package bytecode_test

import (
	"os"
	"testing"
)

const genericNestedMain = `import io;

class Q {
    int v;
    func Q(int v) { this.v = v; }
}

class R {
    int v;
    func R(int v) { this.v = v; }
}

interface Source<T> {
    func get(): T;
}

class QSource implements Source<list<Q>> {
    func get(): list<Q> { return [Q(1)]; }
}

class Holder<T> {
    T item;
    func Holder(T item) { this.item = item; }
    func wrap<U>(U x): Holder<list<U>> { return Holder<list<U>>([x]); }
    static func swrap<U>(U x): Holder<list<U>> { return Holder<list<U>>([x]); }
}

class Box<T> {
    T seed;
    Holder<list<T>> held;
    func Box(T seed, Holder<list<T>> held) { this.seed = seed; this.held = held; }
    func wrap(T x): Holder<list<T>> { return Holder<list<T>>([x]); }
}

class SubBox<T> extends Box<T> {
    func SubBox(T seed, Holder<list<T>> held) { parent(seed, held); }
}

func wrapList<T>(T x): Holder<list<T>> { return Holder<list<T>>([x]); }
func deep<T>(T x): list<Holder<dict<string, list<T>>>> { return [Holder<dict<string, list<T>>>({"a": [x]})]; }
func takes<T>(T x, Holder<list<T>> held): int { return held.item.length(); }
func fromSource<T>(T x, Source<list<T>> source): int { return source.get().length(); }
func gen<T>(T x): generator<Holder<list<T>>> { yield Holder<list<T>>([x]); }
func wrongShape<T>(T x): Holder<list<T>> { any wrong = Holder<set<T>>({x}); return wrong; }

func show(any action): void {
    try {
        io.println("ok ${action()}");
    } catch (TypeError e) {
        io.println(e.message);
    }
}

any held = Holder<list<R>>([R(1)]);
show(func(): any { return wrapList(Q(1)).item.length(); });
show(func(): any { return deep(Q(1))[0].item["a"].length(); });
show(func(): any { return takes(Q(1), Holder<list<Q>>([Q(2)])); });
show(func(): any { return fromSource(Q(1), QSource()); });
show(func(): any { int n = 0; for (any h in gen(Q(1))) { n = n + h.item.length(); } return n; });
show(func(): any { return Holder<int>(1).wrap(Q(1)).item.length(); });
show(func(): any { return Holder.swrap(Q(1)).item.length(); });
show(func(): any { return Box(Q(1), Holder<list<Q>>([Q(2)])).wrap(Q(3)).item.length(); });
show(func(): any { return SubBox(Q(1), Holder<list<Q>>([Q(2)])).wrap(Q(3)).item.length(); });
show(func(): any { return wrongShape(Q(1)); });
show(func(): any { return takes<Q>(Q(1), held); });
`

func TestGenericNestedInferenceParity(t *testing.T) {
	ev, vm := parityOutputs(t, genericNestedMain)
	if ev != vm {
		t.Fatalf("nested inference diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `ok 1
ok 1
ok 1
ok 1
ok 1
ok 1
ok 1
ok 1
ok 1
wrongShape expects Holder<list<T>> return, got Holder<set<Q>>
takes expects Holder<list<Q>> for parameter 'held', got Holder<list<R>>
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

const genericNestedCrossMain = `import io;
import generic_nested_donor as donor;
from generic_nested_donor import Q, Holder;

class LocalBox<T> extends donor.Box<T> {
    func LocalBox(T seed, Holder<list<T>> held) { parent(seed, held); }
}

func show(any action): void {
    try {
        io.println("ok ${action()}");
    } catch (TypeError e) {
        io.println(e.message);
    }
}

any wrong = Holder<list<int>>([1]);
show(func(): any { return donor.wrapList(Q(1)).item.length(); });
show(func(): any { return donor.deep(Q(1))[0].item["a"].length(); });
show(func(): any { return donor.takes(Q(1), Holder<list<Q>>([Q(2)])); });
show(func(): any { return donor.fromSource(Q(1), donor.QSource()); });
show(func(): any { int n = 0; for (any h in donor.gen(Q(1))) { n = n + h.item.length(); } return n; });
show(func(): any { return Holder.swrap(Q(1)).item.length(); });
show(func(): any { return LocalBox(Q(1), Holder<list<Q>>([Q(2)])).wrap(Q(3)).item.length(); });
show(func(): any { return donor.takes<Q>(Q(1), wrong); });
`

func TestGenericNestedInferenceCrossModuleParity(t *testing.T) {
	donor, err := os.ReadFile("../../tests/crossmodule/generic_nested_donor.gb")
	if err != nil {
		t.Fatal(err)
	}
	ev, vm := parityModuleOutputs(t, map[string]string{"generic_nested_donor.gb": string(donor)}, genericNestedCrossMain)
	if ev != vm {
		t.Fatalf("cross-module nested inference diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `ok 1
ok 1
ok 1
ok 1
ok 1
ok 1
ok 1
takes expects Holder<list<generic_nested_donor.Q>> for parameter 'held', got Holder<list<int>>
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
