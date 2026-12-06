package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityStoreCopiesClosureCaptures(t *testing.T) {
	dir := t.TempDir()
	counters := `module counters;
int count = 0;
export func total(): int { return count; }
export func makeCounter(): callable {
    list<int> seen = [];
    return func(): string {
        count = count + 1;
        seen.push(count);
        return "${seen}";
    };
}
`
	if err := os.WriteFile(filepath.Join(dir, "counters.gb"), []byte(counters), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import store;
import counters;
int hits = 0;
func makeLocal(): callable {
    list<int> mine = [];
    return func(): string {
        hits = hits + 1;
        mine.push(hits);
        return "${mine}";
    };
}
let f = makeLocal();
f();
let s = store.Store();
s.set("f", f);
let g = s.get("f");
io.println("${g()} ${f()} ${hits}");
let h = s.get("f");
io.println("${h()} ${hits}");
s.set("pair", [f, f]);
let pair = s.get("pair");
let p0 = pair[0];
let p1 = pair[1];
p0();
io.println("${p1()} ${f()}");
let c = counters.makeCounter();
c();
s.set("c", c);
let d = s.get("c");
io.println("${d()} ${c()} ${counters.total()}");
let vals = s.values();
io.println(vals.length());
s.set("plain", counters.total);
let t = s.get("plain");
io.println(t());
`)
	want := "[1, 2] [1, 3] 3\n" +
		"[1, 4] 4\n" +
		"[1, 3, 5, 6] [1, 3, 7]\n" +
		"[1, 2] [1, 3] 3\n" +
		"3\n" +
		"3\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityStoreClosureCopiesReadConcurrently(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import store;
import async;
func makeLocal(): callable {
    list<int> mine = [];
    return func(int n): int {
        mine.push(n);
        return mine.length();
    };
}
let f = makeLocal();
let s = store.Store();
s.set("f", f);
func run(int n): int {
    let g = s.get("f");
    g(n);
    return g(n);
}
let tasks = [async.run(() => run(1)), async.run(() => run(2)), async.run(() => run(3))];
io.println(async.all(tasks).await());
io.println(f(0));
`)
	want := "[2, 2, 2]\n1\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
