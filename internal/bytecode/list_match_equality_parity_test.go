package bytecode_test

import "testing"

const listMatchEqDonor = `module list_match_eq_donor;

export class Money {
    int cents;
    string note;
    func Money(int cents, string note) { this.cents = cents; this.note = note; }
    func __eq(any other): bool { return other instanceof Money && other.cents == this.cents; }
}

export class Euro extends Money {
    func Euro(int cents, string note) { parent(cents, note); }
}

export interface Keyed {
    func id(): int;
    func __eq(any other): bool { return other instanceof Keyed && other.id() == this.id(); }
}

export class Row implements Keyed {
    int rid;
    string label;
    func Row(int rid, string label) { this.rid = rid; this.label = label; }
    func id(): int { return this.rid; }
}

export func remaining(list<any> values, list<any> drop): list<any> { return values.difference(drop); }
`

func TestListMatchEqualityParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"list_match_eq_donor.gb": listMatchEqDonor}, `import io;
import list_match_eq_donor as d;
from list_match_eq_donor import Money, Euro, Row;

class Local {
    int v;
    string tag;
    func Local(int v, string tag) { this.v = v; this.tag = tag; }
    func __eq(any other): bool { return other instanceof Local && other.v == this.v; }
}

class Pound extends Money {
    func Pound(int cents) { parent(cents, "gbp"); }
}

class Node {
    ?Node next = null;
    int v;
    func Node(int v) { this.v = v; }
}

let id = func(any v): any { return v; };
io.println("${[Money(1, "a")].difference([Money(1, "b")]).length()} ${[Money(1, "a")].intersection([d.Money(1, "z")]).length()} ${d.remaining([Money(2, "a")], [Money(2, "b")]).length()}");
io.println("${[Euro(1, "a")].difference([Euro(1, "b")]).length()} ${[Pound(4)].difference([Pound(4)]).length()} ${[Row(1, "x")].difference([Row(1, "y")]).length()}");
io.println("${[Local(1, "x"), Local(1, "y"), Local(2, "z")].frequencies().length()} ${[Local(1, "x"), Local(2, "y"), Local(2, "z")].mode().tag} ${[[Local(1, "x")]].difference([[Local(1, "q")]]).length()}");
io.println("${[Money(5, "a")].differenceBy([Money(5, "b")], id).length()} ${[Row(3, "a")].intersectionBy([Row(3, "b")], id).length()} ${[Local(1, "a"), 7].difference([7]).length()}");
let f = 1.0 as float;
let n = (0.0 as float) / (0.0 as float);
io.println("${[1].difference([1.0]).length()} ${[1].difference([f]).length()} ${[n].difference([n]).length()} ${[1, 1.0, f].frequencies().length()} ${[[1]].difference([[1.0]]).length()} ${["1"].difference([1]).length()}");
let a = Node(1);
let b = Node(1);
a.next = b;
b.next = a;
list<any> l = [1];
l.push(l);
list<any> m = [1];
m.push(m);
io.println("${a == b} ${[a].difference([b]).length()} ${[a, b].frequencies().length()} ${l == m} ${[l].difference([m]).length()}");
`)
	if ev != vm {
		t.Fatalf("list matching diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "0 1 0\n0 0 0\n2 y 0\n0 1 1\n0 0 1 1 0 1\ntrue 0 1 true 0\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
