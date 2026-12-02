package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const staticFieldDecoratorDonor = `module g5donor;
import io;
func audit(int v): int {
    io.println("audit ${v}");
    if (v > 100) { throw ValueError("over limit"); }
    return v * 10;
}
export class Counter {
    @audit static int total = 1;
}
export func bumpTotal(): void { Counter.total += 1; }
`

const staticFieldDecoratorSource = `import io;
import g5donor as D;
from g5donor import Counter;
func twice(int v): int { io.println("twice ${v}"); return v * 2; }
func plus(int n, int v): int { io.println("plus ${n} ${v}"); return v + n; }
func atMost(int max, int v): int { if (v > max) { throw ValueError("too big"); } return v; }
func base(): int { io.println("base()"); return 5; }
func mark(any fn): any { io.println("method decorator"); return fn; }
class C {
    @twice static int n = 1;
    @mark
    func m(): void {}
    @plus(10) @twice static int k = base();
    @atMost(100) static int capped = 1;
    @Meta.thing static int meta = 4;
    @twice static int unset;
    static func bump(): void { C.n += 1; }
    func setN(int v): void { C.n = v; }
}
class Sub extends C {}
func show(string label, any fn): void {
    try { fn(); io.println(label + ": ok"); } catch (Error e) { io.println(label + ": " + e.message); }
}
io.println("n=${C.n} k=${C.k} meta=${C.meta} unset=${C.unset}");
C.n = 3;
C.n += 1;
C.bump();
C().setN(10);
Sub.n = 4;
any cls = C;
cls.n = 6;
io.println(C.n);
C.meta = 9;
C.unset = 2;
io.println("meta=${C.meta} unset=${C.unset}");
show("capped", func(): void { C.capped = 500; });
io.println(C.capped);
Counter.total = 5;
D.bumpTotal();
io.println(Counter.total);
show("remote", func(): void { Counter.total = 1000; });
io.println(Counter.total);
`

func TestParityStaticFieldDecoratorsAreWriteBarriers(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "g5donor.gb"), []byte(staticFieldDecoratorDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, staticFieldDecoratorSource)
	want := "audit 1\ntwice 1\nmethod decorator\nbase()\ntwice 5\nplus 10 10\n" +
		"n=2 k=20 meta=4 unset=null\n" +
		"twice 3\ntwice 7\ntwice 15\ntwice 10\ntwice 4\ntwice 6\n12\n" +
		"twice 2\nmeta=9 unset=4\n" +
		"capped: too big\n1\n" +
		"audit 5\naudit 51\n510\n" +
		"audit 1000\nremote: over limit\n510\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
