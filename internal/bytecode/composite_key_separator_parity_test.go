package bytecode_test

import "testing"

func TestCompositeKeySeparatorParity(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import store;
import dataframe as df;

@immutable
class Pair {
    string x;
    string y;
    func Pair(string x, string y) { this.x = x; this.y = y; }
}

enum Box { Items(list<string>) }

io.println(([["a", "b"], ["a,sb"]] as set).length());
io.println(([[["a", "b"]], [["a,sb"]], [["a"], "b"]] as set).length());
io.println(([{"a": "b=sc"}, {"a=sb": "c"}] as set).length());
io.println(([{"a": "x", "b": "y"}, {"a": "x,sb=sy"}] as set).length());
io.println(([{"a", "b"}, {"a,sb"}] as set).length());
io.println(([Pair("a,y=sb", "c"), Pair("a", "b,y=sc")] as set).length());
io.println(([Box.Items(["a", "b"]), Box.Items(["a,sb"])] as set).length());
dict<any, int> d = {};
d[["a", "b"]] = 1;
d[["a,sb"]] = 2;
d[{"a": "b=sc"}] = 3;
d[{"a=sb": "c"}] = 4;
io.println("${d.length()} ${d[["a", "b"]]} ${d[["a,sb"]]} ${d[{"a": "b=sc"}]}");
io.println(d.hasKey(["a", "b"]) && !d.hasKey(["a,s"]));
let s = store.Store();
s.set(["a", "b"], 1);
s.set(["a,sb"], 2);
io.println("${s.len()} ${s.get(["a", "b"])}");
io.println([["a", "b"], ["a,sb"]].groupBy(func(any v): any { return v; }).length());
io.println({["a", "b"]}.contains(["a,sb"]));
let f = df.fromDict({"a": ["x\u{1f}y", "x", null, "\u{0}n"], "b": ["z", "y\u{1f}z", "q", "q"], "n": [1, 2, 3, 4]});
io.println("${f.groupBy(["a", "b"]).agg({"n": "count"}).rows()} ${f.groupBy("a").agg({"n": "count"}).rows()}");
`)
	if ev != vm {
		t.Fatalf("composite keys diverged:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `2
3
2
2
2
2
2
4 1 2 3
true
2 1
2
false
4 4
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
