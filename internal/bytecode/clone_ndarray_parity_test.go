package bytecode_test

import "testing"

func TestParityDeepCopiedNDArraysOwnTheirStorage(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import clone;
import store;
import ndarray as nd;
import dataframe as df;
let a = nd.array([[1.0, 2.0], [3.0, 4.0]]);
let c = clone.deep(a);
c.set([0, 0], 99.0);
io.println("${a.get([0, 0])} ${c.get([0, 0])}");
let row = a.slice([[1, 2]]);
let tr = a.t();
let copies = clone.deep([a, row, tr]);
let pa = copies[0];
let prow = copies[1];
let ptr = copies[2];
prow.set([0, 0], 7.0);
io.println("${pa.get([1, 0])} ${ptr.get([0, 1])} ${a.get([1, 0])} ${prow.shape()} ${ptr.shape()}");
let ints = nd.arange(0, 6).reshape([2, 3]);
let ic = [ints].deepCopy()[0];
ic.set([1, 2], 50);
io.println("${ints.toList()} ${ic.toList()} ${ic.dtype()}");
let col = clone.deep(nd.array([[1.0], [2.0]]));
io.println(col.add(nd.array([[10.0, 20.0]])).toList());
let s = store.Store();
s.set("a", a);
let got = s.get("a");
got.set([0, 1], -1.0);
io.println("${a.get([0, 1])} ${s.get("a").get([0, 1])}");
let e = clone.deep(df.col("x").gt(df.lit(1)));
let frame = df.fromDict({"x": [1, 2, 3]});
io.println("${typeof(e)} ${clone.deep(frame).filter(e).rows()} ${frame.rows()}");
`)
	want := "1 99\n" +
		"7 7 3 [1, 2] [2, 2]\n" +
		"[[0, 1, 2], [3, 4, 5]] [[0, 1, 2], [3, 4, 50]] int64\n" +
		"[[11, 21], [12, 22]]\n" +
		"2 2\n" +
		"dataframe.Expr 2 3\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
