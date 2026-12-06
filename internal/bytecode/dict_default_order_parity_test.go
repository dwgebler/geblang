package bytecode_test

import "testing"

func TestDictDefaultsKeepInsertionOrderParity(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;

func built(): any {
    dict<any, any> d = {};
    d["z"] = 1;
    d["a"] = 2;
    return d;
}

class Holder {
    static dict<string, int> table = {"z": 1, "a": 2, "m": 3};
    static dict<string, int> fromCall = built();
    dict<string, int> own = {"z": 1, "a": 2, "m": 3};
    dict<string, int> ownFromCall = built();
}

func keysOf(dict<string, int> opts = {"z": 1, "a": 2}): list<string> {
    return opts.keys();
}

func emptyThenFilled(dict<string, int> opts = {}): list<string> {
    opts["z"] = 1;
    opts["a"] = 2;
    return opts.keys();
}

io.println(Holder.table.keys());
io.println(Holder.fromCall.keys());
io.println(Holder().own.keys());
io.println(Holder().ownFromCall.keys());
io.println(keysOf());
io.println(emptyThenFilled());
io.println(emptyThenFilled());
`)
	want := "[\"z\", \"a\", \"m\"]\n[\"z\", \"a\"]\n[\"z\", \"a\", \"m\"]\n[\"z\", \"a\"]\n[\"z\", \"a\"]\n[\"z\", \"a\"]\n[\"z\", \"a\"]\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
