package bytecode_test

import "testing"

const genericArgsHome = `module ga_home;

export class Q {
    int v;
    func Q(int v) { this.v = v; }
}
`

const genericArgsOwner = `module ga_owner;

from ga_home import Q;

export class Holder<T> {
    T item;
    func Holder(T item) { this.item = item; }
    func put(T x): void { this.item = x; }
    func echo<U>(U x): U { return x; }
    static func make<U>(U x): Holder<U> { return Holder<U>(x); }
}

export class Many<T> {
    list<T> items = [];
    func Many() {}
    func addAll(list<T> xs): void { for (T x in xs) { this.items.push(x); } }
}

export class Sub<T> extends Holder<T> {
    func Sub(T item) { parent(item); }
}

export func ident<T>(T x): T { return x; }
export func firstOf<T>(list<any> xs): T { return xs[0]; }
export func box<T>(T x): Holder<T> { return Holder<T>(x); }
export func ownQ(): Holder<Q> { return Holder<Q>(Q(5)); }
`

const genericArgsRelay = `module ga_relay;

import ga_owner as owner;
import ga_home as home;
import reflect;

export class Q {
    int v;
    func Q(int v) { this.v = v; }
}

export func ownBindings(): string { return "${reflect.typeBindings(owner.Holder<Q>(Q(1)))}"; }
export func rejectsHomeQ(): string {
    try {
        owner.ident<Q>(home.Q(1));
    } catch (TypeError e) {
        return e.message;
    }
    return "accepted";
}
`

const genericArgsMain = `import io;
import reflect;
import ga_home as home;
import ga_owner as owner;
import ga_relay as relay;

class Q {
    int v;
    func Q(int v) { this.v = v; }
}

type QAlias = Q;

class LocalHolder extends owner.Holder<Q> {
    func LocalHolder(Q q) { parent(q); }
}

func show(any action): void {
    try {
        io.println("ok ${action()}");
    } catch (Error e) {
        io.println(e.message);
    }
}

list<any> foreign = [home.Q(1)];
any h = owner.Holder<Q>(Q(1));
any many = owner.Many<Q>();
show(func(): any { return reflect.typeBindings(owner.Holder<Q>(Q(1))); });
show(func(): any { return owner.Holder<Q>(home.Q(1)); });
show(func(): any { return reflect.typeBindings(owner.Holder<home.Q>(home.Q(1))); });
show(func(): any { return owner.ident<Q>(Q(2)).v; });
show(func(): any { return owner.ident<Q>(home.Q(2)); });
show(func(): any { h.put(home.Q(3)); return 0; });
show(func(): any { return h.echo<Q>(Q(4)).v; });
show(func(): any { return h.echo<Q>(home.Q(4)); });
show(func(): any { return reflect.typeBindings(owner.Holder.make<Q>(Q(5))); });
show(func(): any { return owner.Holder.make<Q>(home.Q(5)); });
show(func(): any { return owner.firstOf<Q>([home.Q(6)]); });
show(func(): any { return reflect.typeBindings(owner.box<Q>(Q(1))); });
show(func(): any { return reflect.typeBindings(owner.box(Q(1))); });
show(func(): any { return reflect.typeBindings(owner.ownQ()); });
show(func(): any { return reflect.typeBindings(owner.Holder<QAlias>(Q(1))); });
show(func(): any { return owner.Holder<QAlias>(home.Q(1)); });
show(func(): any { return reflect.typeBindings(owner.Holder<list<Q>>([Q(1)])); });
show(func(): any { return owner.Holder<list<Q>>(foreign); });
show(func(): any { many.addAll([Q(1)]); return many.items.length(); });
show(func(): any { many.addAll(foreign); return 0; });
show(func(): any { many.items.push(home.Q(1)); return 0; });
show(func(): any { return owner.Sub<Q>(home.Q(1)); });
show(func(): any { any l = LocalHolder(Q(1)); l.put(home.Q(1)); return 0; });
show(func(): any { return relay.ownBindings(); });
show(func(): any { return relay.rejectsHomeQ(); });
show(func(): any { return owner.Holder<relay.Q>(Q(1)); });
`

func TestGenericArgsResolveInCallerScopeParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{
		"ga_home.gb":  genericArgsHome,
		"ga_owner.gb": genericArgsOwner,
		"ga_relay.gb": genericArgsRelay,
	}, genericArgsMain)
	if ev != vm {
		t.Fatalf("generic argument scope diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `ok {"T": "Q"}
Holder expects Q for parameter 'item', got ga_home.Q
ok {"T": "ga_home.Q"}
ok 2
ident expects Q for parameter 'x', got ga_home.Q
Holder.put expects Q for parameter 'x', got ga_home.Q
ok 4
Holder.echo expects Q for parameter 'x', got ga_home.Q
ok {"T": "Q"}
Holder.make expects Q for parameter 'x', got ga_home.Q
firstOf expects Q return, got ga_home.Q
ok {"T": "Q"}
ok {"T": "Q"}
ok {"T": "ga_home.Q"}
ok {"T": "Q"}
Holder expects Q for parameter 'item', got ga_home.Q
ok {"T": "list<Q>"}
Holder expects list<Q> for parameter 'item', got list (element at index 0 is ga_home.Q)
ok 1
Many.addAll expects list<Q> for parameter 'xs', got list (element at index 0 is ga_home.Q)
cannot push ga_home.Q to list<Q>
Sub expects Q for parameter 'item', got ga_home.Q
Holder.put expects Q for parameter 'x', got ga_home.Q
ok {"T": "ga_relay.Q"}
ok ident expects ga_relay.Q for parameter 'x', got ga_home.Q
Holder expects ga_relay.Q for parameter 'item', got Q
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
