package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const cloneClosureCountersModule = `module counters;
int count = 0;
export func total(): int { return count; }
export func makeCounter(): callable {
    list<int> seen = [];
    return func(): string {
        count = count + 1;
        seen.push(count);
        return "${count} ${seen}";
    };
}
export func bump(): int {
    count = count + 1;
    return count;
}
`

const cloneClosureMain = `import io;
import clone;
import counters;
from counters import bump;
int hits = 0;
list<int> trail = [];
func makeLocal(): callable {
    list<int> mine = [];
    return func(): string {
        hits = hits + 1;
        trail.push(hits);
        mine.push(hits);
        return "${hits} ${mine}";
    };
}
func named(): int {
    hits = hits + 10;
    return hits;
}
func outer(): callable {
    list<int> a = [];
    return func(): callable {
        list<int> b = [];
        return func(): string {
            hits = hits + 1;
            a.push(hits);
            b.push(hits);
            return "${a} ${b}";
        };
    };
}
class Holder {
    callable cb;
    int n = 0;
    func Holder() {
        this.cb = () => this.tick();
    }
    func tick(): int {
        this.n = this.n + 1;
        hits = hits + 100;
        return this.n;
    }
}
let f = makeLocal();
io.println(f());
let g = clone.deep(f);
io.println(g());
io.println(f());
io.println("${hits} ${trail}");
let n = clone.deep(named);
io.println(n());
let pair = clone.deep([f, f]);
let p0 = pair[0];
let p1 = pair[1];
io.println(p0());
io.println(p1());
io.println(f());
let inner = outer()();
io.println(inner());
let innerCopy = [inner].deepCopy()[0];
io.println(innerCopy());
io.println(inner());
let h = Holder();
let hcb = h.cb;
hcb();
let h2 = clone.deep(h);
let h2cb = h2.cb;
io.println("${h2cb()} ${h.n} ${h2.n}");
let c = counters.makeCounter();
io.println(c());
let d = clone.deep(c);
io.println(d());
io.println(c());
let b = clone.deep(bump);
io.println(b());
let mb = clone.deep(counters.bump);
io.println(mb());
io.println("${counters.total()} ${hits}");
`

func TestParityDeepCopiedClosuresShareModuleGlobals(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "counters.gb"), []byte(cloneClosureCountersModule), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, cloneClosureMain)
	want := "1 [1]\n" +
		"2 [1, 2]\n" +
		"3 [1, 3]\n" +
		"3 [1, 2, 3]\n" +
		"13\n" +
		"14 [1, 3, 14]\n" +
		"15 [1, 3, 14, 15]\n" +
		"16 [1, 3, 16]\n" +
		"[17] [17]\n" +
		"[17, 18] [17, 18]\n" +
		"[17, 19] [17, 19]\n" +
		"2 1 2\n" +
		"1 [1]\n" +
		"2 [1, 2]\n" +
		"3 [1, 3]\n" +
		"4\n" +
		"5\n" +
		"5 219\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
