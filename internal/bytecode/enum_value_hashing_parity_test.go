package bytecode_test

import "testing"

func TestEnumVariantHashingParity(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import store;

enum Role { Admin, User, Guest }
enum Other { Admin, User }
enum Shape { Circle(int), Pair(string, string), Tags(list<string>), Nested(Role) }

func admin(): Role { return Role.Admin; }

let roles = [Role.Admin, Role.Admin, Role.User] as set;
io.println("${roles.length()} ${roles.contains(admin())} ${roles.contains(Role.Guest)}");
roles.add(admin()).add(Role.Guest);
roles.remove(Role.User);
io.println("${roles.length()} ${roles}");
let a = {Role.Admin, Role.User};
let b = {Role.User, Role.Guest};
io.println("${a.union(b)} ${a.intersection(b)} ${a.difference(b)} ${a == {admin(), Role.User}}");
dict<Role, int> counts = {};
counts[Role.Admin] = 1;
counts[admin()] = 2;
counts[Role.User] = 3;
io.println("${counts.length()} ${counts[Role.Admin]} ${counts.hasKey(admin())} ${counts.keys()}");
counts.remove(admin());
io.println("${counts}");
let shapes = {Shape.Circle(1), Shape.Circle(1), Shape.Circle(2), Shape.Nested(Role.Admin), Shape.Nested(admin())};
io.println("${shapes.length()} ${shapes.contains(Shape.Nested(Role.Admin))} ${shapes.contains(Shape.Circle(3))}");
let pairs = {Shape.Pair("a,sb", "c"), Shape.Pair("a", "b,sc"), Shape.Tags(["x"]), Shape.Tags(["x"])};
io.println(pairs.length());
io.println("${{Role.Admin, Other.Admin}.length()} ${Role.Admin == Other.Admin}");
let list = [Role.Admin, Role.User, Role.Admin, Other.Admin];
io.println("${list.indexOf(admin())} ${list.unique()} ${list.frequencies()} ${list.mode()}");
io.println("${list.difference([admin()])} ${list.intersection([Other.Admin])}");
let grouped = list.groupBy(func(any r): any { return r; });
io.println("${grouped.length()} ${grouped[Role.Admin].length()}");
let s = store.Store();
s.set(Role.Admin, 1);
s.set(admin(), 2);
s.set(Other.Admin, 3);
io.println("${s.len()} ${s.get(Role.Admin)} ${s.get(Other.Admin)}");
let copy = shapes.deepCopy();
io.println(copy.contains(Shape.Circle(2)));
`)
	if ev != vm {
		t.Fatalf("enum hashing diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `2 true false
2 set{Role.Admin, Role.Guest}
set{Role.Admin, Role.Guest, Role.User} set{Role.User} set{Role.Admin} true
2 2 true [Role.Admin, Role.User]
{Role.User: 3}
3 true false
3
2 false
0 [Role.Admin, Role.User, Other.Admin] {Role.Admin: 2, Role.User: 1, Other.Admin: 1} Role.Admin
[Role.User, Other.Admin] [Other.Admin]
3 2
2 2 3
true
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

const enumHashDonor = `module enum_hash_donor;

export enum Role { Admin, User }
export enum Shape { Circle(int) }

export func admin(): Role { return Role.Admin; }
export func roles(): set<Role> { return {Role.Admin, Role.User, Role.Admin}; }
export func has(set<Role> roles, Role role): bool { return roles.contains(role); }
export func lookup(dict<Shape, string> names, Shape shape): ?string { return names.get(shape); }
`

const enumHashTwin = `module enum_hash_twin;

export enum Role { Admin, User }
`

func TestEnumVariantHashingCrossModuleParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{
		"enum_hash_donor.gb": enumHashDonor,
		"enum_hash_twin.gb":  enumHashTwin,
	}, `import io;
import enum_hash_donor;
import enum_hash_donor as d;
import enum_hash_twin as twin;
from enum_hash_donor import Role, Shape;

let roles = [Role.Admin, d.Role.Admin, enum_hash_donor.Role.Admin, d.admin()] as set;
io.println("${roles.length()} ${d.has(roles, Role.Admin)} ${d.roles().length()}");
dict<Shape, string> names = {Shape.Circle(1): "one"};
names[d.Shape.Circle(1)] = "uno";
io.println("${names.length()} ${d.lookup(names, Shape.Circle(1))}");
let mixed = {Role.Admin, twin.Role.Admin, d.Role.Admin};
io.println("${mixed.length()} ${Role.Admin == twin.Role.Admin} ${[Role.Admin].difference([twin.Role.Admin]).length()}");
`)
	if ev != vm {
		t.Fatalf("cross-module enum hashing diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "1 true 2\n1 uno\n2 false 1\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
