package bytecode_test

import "testing"

const foreignScopeHome = `module scope_home;

export class Q {
    int x;
    func Q(int x) { this.x = x; }
}
`

const foreignScopeOwner = `module scope_owner;

from scope_home import Q;
from scope_home import Q as Kew;
import scope_home as alias;

export class Box {
    Q q = Q(1);
    Kew renamed = Kew(1);
    alias.Q aq = alias.Q(1);
    list<Q> qs = [];
    dict<string, Q> named = {};
    ?Q maybe = null;
    static Q shared = Q(1);
    func Box() {}
    func take(Q q): void {}
    func give(any v): Q { return v; }
}

export class Made {
    Q q;
    func Made(Q q) { this.q = q; }
}
`

func TestForeignFieldTypeScopeParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{
		"scope_home.gb":  foreignScopeHome,
		"scope_owner.gb": foreignScopeOwner,
	}, `import io;
import scope_owner as o;
import scope_home as h;

class Q {
    int x;
    func Q(int x) { this.x = x; }
}

class Sub extends o.Box {
    func Sub() { parent(); }
}

func localQ(): any { return Q(1); }
func rejected(any f): string {
    try {
        f();
    } catch (TypeError e) {
        return "rejected";
    }
    return "accepted";
}
io.println(rejected(func(): void { let b = o.Box(); b.q = localQ(); }));
io.println(rejected(func(): void { let b = o.Box(); b.renamed = localQ(); }));
io.println(rejected(func(): void { let b = o.Box(); b.aq = localQ(); }));
io.println(rejected(func(): void { let b = o.Box(); list<any> xs = [localQ()]; b.qs = xs; }));
io.println(rejected(func(): void { let b = o.Box(); b.qs.push(localQ()); }));
io.println(rejected(func(): void { let b = o.Box(); dict<string, any> d = {"a": localQ()}; b.named = d; }));
io.println(rejected(func(): void { let b = o.Box(); b.maybe = localQ(); }));
io.println(rejected(func(): void { o.Box.shared = localQ(); }));
io.println(rejected(func(): void { let s = Sub(); s.q = localQ(); }));
io.println(rejected(func(): void { let b = o.Box(); b.take(localQ()); }));
io.println(rejected(func(): void { let b = o.Box(); b.give(localQ()); }));
io.println(rejected(func(): void { o.Made(localQ()); }));
let b = o.Box();
b.q = h.Q(2);
b.renamed = h.Q(3);
b.maybe = h.Q(4);
b.qs = [h.Q(5)];
let s = Sub();
s.q = h.Q(6);
io.println("${b.q.x} ${b.renamed.x} ${b.maybe.x} ${b.qs.length()} ${s.q.x}");
try {
    let w = o.Box();
    w.q = localQ();
} catch (TypeError e) {
    io.println(e.message);
}
try {
    let w = Sub();
    w.maybe = localQ();
} catch (TypeError e) {
    io.println(e.message);
}
`)
	if ev != vm {
		t.Fatalf("foreign field scope diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `rejected
rejected
rejected
rejected
rejected
rejected
rejected
rejected
rejected
rejected
rejected
rejected
2 3 4 1 6
cannot assign Q to scope_home.Q field Box.q
cannot assign Q to ?scope_home.Q field Sub.maybe
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
