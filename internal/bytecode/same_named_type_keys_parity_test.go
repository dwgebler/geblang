package bytecode_test

import "testing"

const sameNamedKeysHome = `module same_named_home;

@immutable
export class Point {
    int x;
    func Point(int x) { this.x = x; }
}

export class Box {
    int v;
    func Box(int v) { this.v = v; }
}

export class Oops extends Error {
    func Oops(string m) { parent(m); }
}

export enum Role { Admin, User }

export func point(int x): Point { return Point(x); }
export func has(set<any> values, any value): bool { return values.contains(value); }
export func remaining(list<any> values, list<any> drop): list<any> { return values.difference(drop); }
`

const sameNamedKeysTwin = `module same_named_twin;

@immutable
export class Point {
    int x;
    func Point(int x) { this.x = x; }
}

export class Box {
    int v;
    func Box(int v) { this.v = v; }
}

export class Oops extends Error {
    func Oops(string m) { parent(m); }
}

export enum Role { Admin, User }
`

func TestSameNamedTypeKeysParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{
		"same_named_home.gb": sameNamedKeysHome,
		"same_named_twin.gb": sameNamedKeysTwin,
	}, `import io;
import same_named_home;
import same_named_home as h;
import same_named_twin as w;
from same_named_home import Point, Box;

@immutable
class Local extends Point {
    func Local(int x) { parent(x); }
}

io.println(([h.Point(1), w.Point(1)] as set).length());
io.println(([h.Point(1), Point(1), same_named_home.Point(1), h.point(1)] as set).length());
io.println(([Local(1), Point(1)] as set).length());
dict<any, string> names = {};
names[h.Point(1)] = "home";
names[w.Point(1)] = "twin";
names[Point(1)] = "again";
io.println("${names.length()} ${names[h.point(1)]} ${names[w.Point(1)]}");
io.println("${h.has({w.Point(1)}, Point(1))} ${h.has({Point(1)}, h.point(1))}");
io.println("${h.Box(1) == w.Box(1)} ${h.Box(1) == Box(1)} ${h.Oops("x") == w.Oops("x")} ${h.Oops("x") == h.Oops("x")}");
io.println("${[h.Box(1)].difference([w.Box(1)]).length()} ${[h.Box(1)].difference([Box(1)]).length()} ${[Box(1)].difference([Box(2)]).length()}");
io.println("${[h.Point(1)].intersection([w.Point(1)]).length()} ${h.remaining([Point(1)], [w.Point(1)]).length()} ${h.remaining([Point(1)], [Point(1)]).length()}");
io.println("${[[h.Role.Admin]].difference([[w.Role.Admin]]).length()} ${[[h.Role.Admin]].difference([[h.Role.Admin]]).length()}");
io.println("${[{"r": h.Role.User}].intersection([{"r": w.Role.User}]).length()}");
io.println("${[h.Box(1), w.Box(1), Box(1)].frequencies().length()} ${[Box(1), Box(2), Box(2)].mode().v}");
io.println("${[h.Box(1), w.Box(1), Box(1)].frequencies().values()}");
io.println("${[h.Oops("x")].difference([w.Oops("x")]).length()} ${[h.Oops("x")].difference([h.Oops("x")]).length()}");
let id = func(any v): any { return v; };
io.println("${[h.Box(1)].differenceBy([w.Box(1)], id).length()} ${[h.Box(1)].intersectionBy([Box(1)], id).length()}");
io.println("${[h.Box] .difference([w.Box]).length()} ${[h.Box].difference([Box]).length()}");
`)
	if ev != vm {
		t.Fatalf("same-named type keys diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `2
1
2
2 again twin
false true
false true false true
1 0 1
0 1 0
1 0
0
2 2
[2, 1]
1 0
1 1
1 0
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

func TestSameNamedCyclicInstancesMatchParity(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;

class Node {
    ?Node next;
    int v;
    func Node(int v) { this.v = v; this.next = null; }
}

let a = Node(1);
let b = Node(1);
a.next = b;
b.next = a;
io.println([a].difference([b]).length());
io.println([a, b].frequencies().length());
`)
	if ev != vm {
		t.Fatalf("cyclic instance match keys diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "0\n1\n"; ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
