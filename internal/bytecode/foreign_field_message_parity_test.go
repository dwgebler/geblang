package bytecode_test

import "testing"

const fieldMessageRoleA = `module field_msg_a;

export class Role {
    string name;
    func Role(string name) { this.name = name; }
}
`

const fieldMessageRoleB = `module field_msg_b;

export class Role {
    string name;
    func Role(string name) { this.name = name; }
}
`

const fieldMessageOwner = `module field_msg_owner;

from field_msg_a import Role;

export class Box {
    list<Role> roles = [];
    dict<string, Role> byName = {};
    set<Role> unique = {};
    static list<Role> shared = [];
    func Box() {}
}
`

func TestForeignFieldMessageParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{
		"field_msg_a.gb":     fieldMessageRoleA,
		"field_msg_b.gb":     fieldMessageRoleB,
		"field_msg_owner.gb": fieldMessageOwner,
	}, `import io;
import field_msg_b as tb;
import field_msg_owner as o;

class SubBox extends o.Box {
    func SubBox() { parent(); }
}

func show(any action): void {
    try {
        action();
        io.println("accepted");
    } catch (TypeError e) {
        io.println(e.message);
    }
}
show(func(): void { let s = SubBox(); list<any> xs = [tb.Role("x")]; s.roles = xs; });
show(func(): void { let s = o.Box(); list<any> xs = [tb.Role("x")]; s.roles = xs; });
show(func(): void { let s = SubBox(); dict<string, any> d = {"k": tb.Role("x")}; s.byName = d; });
show(func(): void { let s = SubBox(); set<any> xs = {tb.Role("x")}; s.unique = xs; });
show(func(): void { list<any> xs = [tb.Role("x")]; o.Box.shared = xs; });
`)
	if ev != vm {
		t.Fatalf("field mismatch messages diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `cannot assign list to list<field_msg_a.Role> field SubBox.roles (element at index 0 is field_msg_b.Role)
cannot assign list to list<field_msg_a.Role> field Box.roles (element at index 0 is field_msg_b.Role)
cannot assign dict to dict<string, field_msg_a.Role> field SubBox.byName (value for key k is field_msg_b.Role)
cannot assign set to set<field_msg_a.Role> field SubBox.unique (element <field_msg_b.Role> is field_msg_b.Role)
cannot assign list to list<field_msg_a.Role> field Box.shared (element at index 0 is field_msg_b.Role)
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
