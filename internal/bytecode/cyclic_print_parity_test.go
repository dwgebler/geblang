package bytecode_test

import "testing"

const cyclicPrintDonor = `module cyc_print;

export class Node {
    string name;
    list<any> next = [];
    func Node(string name) { this.name = name; }
}

export func render(any value): string {
    return "${value}";
}
`

func TestCyclicPrintParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"cyc_print.gb": cyclicPrintDonor}, `import io;
import cyc_print;

enum Wrap { Of(any) }

class Shown {
    list<any> items = [];
    func Shown() {}
    func __string(): string { return "Shown(${this.items})"; }
}

list<any> l = [1, "a"];
l.push(l);
l.push(l);
io.println(l);
io.println("${l}");
io.println(l as string);
io.println(cyc_print.render(l));
dict<string, any> d = {"x": 1};
d["self"] = d;
d["list"] = [d];
io.println(d);
list<any> inner = [];
any w = Wrap.Of(inner);
inner.push(w);
io.println(w);
cyc_print.Node n = cyc_print.Node("n");
n.next.push(n);
n.next.push(n.next);
io.println(dump(n));
io.println(dump(d));
Shown s = Shown();
s.items.push(s);
s.items.push(s.items);
io.println(s);
list<any> shared = [1];
io.println([shared, shared]);
`)
	if ev != vm {
		t.Fatalf("cyclic printing diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `[1, "a", [...], [...]]
[1, "a", [...], [...]]
[1, "a", [...], [...]]
[1, "a", [...], [...]]
{"x": 1, "self": {...}, "list": [{...}]}
Wrap.Of([Wrap.Of([...])])
Node{name: string("n"), next: list[Node{...}, list[...]]}
dict{string("list"): list[dict{...}], string("self"): dict{...}, string("x"): int(1)}
Shown([<Shown>, [...]])
[[1], [1]]
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
