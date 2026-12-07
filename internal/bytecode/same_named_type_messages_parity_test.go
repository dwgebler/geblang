package bytecode_test

import "testing"

const sameNamedMessagesHome = `module msg_home;

export enum Role { Admin, User }

export class Q {
    int x;
    func Q(int x) { this.x = x; }
}
`

const sameNamedMessagesTwin = `module msg_twin;

export enum Role { Admin, User }

export class Q {
    int x;
    func Q(int x) { this.x = x; }
}
`

const sameNamedMessagesOwner = `module msg_owner;

from msg_home import Q, Role;

export class Box {
    Q q = Q(1);
}

export class SubBox extends Box {}

export func give(any v): Q { return v; }
export func giveAll(any v): set<Role> {
    set<any> s = {v};
    return s;
}
`

func TestSameNamedTypeMessagesParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{
		"msg_home.gb":  sameNamedMessagesHome,
		"msg_twin.gb":  sameNamedMessagesTwin,
		"msg_owner.gb": sameNamedMessagesOwner,
	}, `import io;
import msg_twin as tw;
import msg_owner as o;
from msg_home import Role, Q;

func twinRole(): any { return tw.Role.Admin; }
func twinQ(): any { return tw.Q(1); }
func collect(): set<Role> {
    set<any> s = {twinRole()};
    return s;
}
func one(): Role { return twinRole(); }
func takes(Role r): void {}
func takesList(list<Role> r): void {}
func roles(): generator<Role> { yield twinRole(); }
class Holder {
    Role r = Role.Admin;
    list<Q> qs = [];
}
func tryIt(any f): void {
    try {
        f();
    } catch (Error e) {
        io.println(e.message);
    }
}
tryIt(func(): void { collect(); });
tryIt(func(): void { one(); });
tryIt(func(): void { takes(twinRole()); });
tryIt(func(): void { list<any> xs = [twinRole()]; takesList(xs); });
tryIt(func(): void { for (r in roles()) {} });
tryIt(func(): void { let h = Holder(); h.r = twinRole(); });
tryIt(func(): void { let h = Holder(); list<any> xs = [twinQ()]; h.qs = xs; });
tryIt(func(): void { Q x = twinQ(); });
tryIt(func(): void { list<Q> xs = [twinQ()]; });
tryIt(func(): void { dict<string, Q> d = {"a": twinQ()}; });
tryIt(func(): void { list<any> raw = [twinQ()]; let xs = raw as list<Q>; });
tryIt(func(): void { o.give(tw.Q(1)); });
tryIt(func(): void { o.giveAll(tw.Role.User); });
tryIt(func(): void { let b = o.Box(); b.q = twinQ(); });
tryIt(func(): void { let b = o.SubBox(); b.q = twinQ(); });
tryIt(func(): void { Role r = Role.Admin; r = twinRole(); });
`)
	if ev != vm {
		t.Fatalf("same-named type messages diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `collect expects set<msg_home.Role> return, got set<msg_twin.Role>
one expects msg_home.Role return, got msg_twin.Role
takes expects msg_home.Role for parameter 'r', got msg_twin.Role
takesList expects list<msg_home.Role> for parameter 'r', got list (element at index 0 is msg_twin.Role)
roles expects msg_home.Role yield, got msg_twin.Role
cannot assign msg_twin.Role to msg_home.Role field Holder.r
cannot assign list to list<msg_home.Q> field Holder.qs (element at index 0 is msg_twin.Q)
type error: cannot assign msg_twin.Q to msg_home.Q
type error: cannot assign list to list<msg_home.Q> (element at index 0 is msg_twin.Q)
type error: cannot assign dict to dict<string, msg_home.Q> (value for key a is msg_twin.Q)
cannot cast list to list<msg_home.Q>: [0] is msg_twin.Q, not msg_home.Q
give expects msg_home.Q return, got msg_twin.Q
giveAll expects set<msg_home.Role> return, got set<msg_twin.Role>
cannot assign msg_twin.Q to msg_home.Q field Box.q
cannot assign msg_twin.Q to msg_home.Q field SubBox.q
type error: cannot assign msg_twin.Role to msg_home.Role
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
