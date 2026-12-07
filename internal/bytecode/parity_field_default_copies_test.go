package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityFieldDefaultCopiesPerConstruction(t *testing.T) {
	source := `import io;

class Record {
    int id;
    string name = "n";
    float score = 0.5f;
    list<string> tags = [];
    dict<string, int> counts = {};
    set<int> seen = {};
    list raw = [];
    ?string note = null;
    func Record(int id) { this.id = id; }
}

class Holder<T> {
    T value = 1;
    list<T> items = [];
    func Holder() {}
}

@immutable
class Frozen {
    list<int> values = [];
    func Frozen() {}
}

class Base {
    list<int> history = [];
    func Base() {}
}

class Child extends Base {
    dict<string, string> extra = {};
    func Child() { parent(); }
}

func pushAny(any target, any value): string {
    try {
        target.push(value);
        return "ok";
    } catch (TypeError e) {
        return e.message;
    }
}

func putAny(any target, any key, any value): string {
    try {
        target[key] = value;
        return "ok";
    } catch (TypeError e) {
        return e.message;
    }
}

for (int i = 0; i < 3; i++) {
    let r = Record(i);
    io.println("${r.id} ${r.name} ${r.score} ${r.tags} ${r.counts} ${r.seen.length()} ${r.raw} ${r.note}");
    io.println(pushAny(r.tags, 1) + " | " + putAny(r.counts, "k", "v") + " | " + pushAny(r.raw, 1));
    r.tags.push("t${i}");
    r.counts["c"] = i;
    r.seen.add(i);
}
for (int i = 0; i < 2; i++) {
    try {
        let s = Holder<string>();
        io.println(s.value);
    } catch (TypeError e) {
        io.println(e.message);
    }
    let h = Holder<int>();
    io.println("${h.value} ${h.items} ${pushAny(h.items, "x")}");
    h.items.push(i);
}
let f1 = Frozen();
let f2 = Frozen();
f1.values.push(1);
io.println(f2.values);
try {
    f2.values = [2];
} catch (ImmutableError e) {
    io.println(e.message);
}
let c1 = Child();
let c2 = Child();
c1.history.push(1);
c1.extra["k"] = "v";
io.println("${c2.history} ${c2.extra} ${pushAny(c2.history, "s")}");
`
	want := `0 n 0.5 [] {} 0 [] null
cannot push int to list<string> | cannot assign string to dict<string, int> | ok
1 n 0.5 [] {} 0 [] null
cannot push int to list<string> | cannot assign string to dict<string, int> | ok
2 n 0.5 [] {} 0 [] null
cannot push int to list<string> | cannot assign string to dict<string, int> | ok
cannot assign int to T (string) field Holder.value
1 [] cannot push string to list<int>
cannot assign int to T (string) field Holder.value
1 [] cannot push string to list<int>
[]
cannot modify frozen instance of Frozen
[] {} cannot push string to list<int>
`
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityFieldDefaultCopiesAcrossModules(t *testing.T) {
	dir := t.TempDir()
	donor := `module fielddefaultdonor;
export class Store {
    list<string> keys = [];
    dict<string, int> hits = {};
    int limit = 10;
    func Store() {}
}
export class Holder<T> {
    T value = 1;
    func Holder() {}
}
`
	if err := os.WriteFile(filepath.Join(dir, "fielddefaultdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import fielddefaultdonor as d;

class Local extends d.Store {
    set<string> flags = {};
    func Local() { parent(); }
}

for (int i = 0; i < 3; i++) {
    let l = Local();
    let s = d.Store();
    io.println("${l.keys} ${l.hits} ${l.flags.length()} ${l.limit} ${s.keys}");
    l.keys.push("k");
    l.hits["h"] = i;
    l.flags.add("f");
    s.keys.push("s");
    try {
        any keys = l.keys;
        keys.push(i);
    } catch (TypeError e) {
        io.println(e.message);
    }
    try {
        let h = d.Holder<string>();
        io.println(h.value);
    } catch (TypeError e) {
        io.println(e.message);
    }
}
`
	want := `[] {} 0 10 []
cannot push int to list<string>
cannot assign int to T (string) field Holder.value
[] {} 0 10 []
cannot push int to list<string>
cannot assign int to T (string) field Holder.value
[] {} 0 10 []
cannot push int to list<string>
cannot assign int to T (string) field Holder.value
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
