package bytecode_test

import "testing"

const wideCyclicDonor = `module wide_cyc;

export class Node {
    string name;
    list<Node> next = [];
    func Node(string name) { this.name = name; }
}

export func ring(string name, int times): Node {
    Node n = Node(name);
    for (int i in range(0, times)) { n.next.push(n); }
    return n;
}
`

func TestWideCyclicEqualityParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"wide_cyc.gb": wideCyclicDonor}, `import io;
import test;
import wide_cyc;

func selfList(int times): list<any> {
    list<any> l = [];
    for (int i in range(0, times)) { l.push(l); }
    return l;
}

func selfDict(int times): dict<string, any> {
    dict<string, any> d = {};
    for (int i in range(0, times)) { d["k${i}"] = d; }
    return d;
}

list<any> wide = selfList(10);
list<any> other = selfList(10);
io.println(wide == other);
other.push(1);
io.println(wide == other);
io.println(selfDict(10) == selfDict(10));
io.println(selfDict(10) == selfDict(9));
io.println(wide_cyc.ring("a", 10) == wide_cyc.ring("a", 10));
io.println(wide_cyc.ring("a", 10) == wide_cyc.ring("b", 10));
io.println([1, wide].contains(selfList(10)));
io.println([wide].difference([selfList(10)]).length());
io.println([wide].intersection([selfList(10)]).length());
`)
	if ev != vm {
		t.Fatalf("wide cyclic equality diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "true\nfalse\ntrue\nfalse\ntrue\nfalse\ntrue\n0\n1\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
