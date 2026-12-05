package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const generatorCleanupDonor = `module gencleanupdonor;
import io;
export func items(string tag): generator<int> {
    defer io.println("donor defer ${tag}");
    try {
        yield 1;
        yield 2;
    } finally {
        io.println("donor finally ${tag}");
    }
}
export class Source {
    func each(): generator<int> {
        defer io.println("donor method defer");
        yield 10;
        yield 20;
    }
}
`

func TestParityGeneratorCleanupRunsBeforeConsumerContinues(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "gencleanupdonor.gb"), []byte(generatorCleanupDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import collections;
import gencleanupdonor;
func gen(string tag): generator<int> {
    defer io.println("defer ${tag}");
    try {
        yield 1;
        yield 2;
    } catch (any e) {
        io.println("WRONG ${tag}");
    } finally {
        io.println("finally ${tag}");
    }
}
class Res {
    string tag;
    func Res(string tag) { this.tag = tag; }
    func __enter(): Res { io.println("enter"); return this; }
    func __exit(): void { io.println("exit"); }
}
func withGen(): generator<int> {
    with (r = Res("w")) {
        yield 1;
        yield 2;
    }
}
class Box {
    func each(): generator<int> { defer io.println("method defer"); yield 1; yield 2; }
    static func all(): generator<int> { defer io.println("static defer"); yield 1; yield 2; }
}
class SubBox extends Box {}
func outer(): generator<int> {
    defer io.println("outer defer");
    for (x in gen("inner")) { yield x; }
}
func side(int x): int { io.println("side ${x}"); return x; }
func firstOf(): int { for (x in gen("ret")) { return x; } return 0; }
for (x in gen("break")) { io.println("x ${x}"); break; }
for (x in gen("exhaust")) { io.println("x ${x}"); }
let g = gen("close");
io.println(g.next());
g.close();
let d = gen("peek");
io.println(d.next());
io.println(d.done());
io.println(d.next());
io.println(d.done());
for (x in withGen()) { io.println("x ${x}"); break; }
for (x in Box().each()) { io.println("x ${x}"); break; }
for (x in SubBox().each()) { io.println("x ${x}"); break; }
for (x in Box.all()) { io.println("x ${x}"); break; }
for (x in outer()) { io.println("x ${x}"); break; }
let cg = func(): generator<int> { defer io.println("closure defer"); yield 1; yield 2; };
for (x in cg()) { io.println("x ${x}"); break; }
for (x in (side(v) for v in [1, 2, 3])) { io.println("x ${x}"); break; }
for (x in collections.lazyMap(gen("lazy"), func(int v): int { return v * 10; })) { io.println("x ${x}"); break; }
io.println(firstOf());
try { for (x in gen("throw")) { throw Error("boom"); } } catch (Error e) { io.println("caught ${e.message}"); }
try { for (x in gen("fault")) { let z = 1 / (x - 1); } } catch (any e) { io.println("caught fault"); }
for (a in gen("o")) { for (b in gen("i")) { io.println("${a}${b}"); break; } break; }
for (x in gencleanupdonor.items("cm")) { io.println("x ${x}"); break; }
for (x in gencleanupdonor.Source().each()) { io.println("x ${x}"); break; }
let ab = gen("abandoned");
io.println(ab.next());
io.println("end");
`)
	want := "x 1\nfinally break\ndefer break\n" +
		"x 1\nx 2\nfinally exhaust\ndefer exhaust\n" +
		"1\nfinally close\ndefer close\n" +
		"1\nfalse\n2\nfinally peek\ndefer peek\ntrue\n" +
		"enter\nx 1\nexit\n" +
		"x 1\nmethod defer\nx 1\nmethod defer\nx 1\nstatic defer\n" +
		"x 1\nfinally inner\ndefer inner\nouter defer\n" +
		"x 1\nclosure defer\n" +
		"side 1\nx 1\n" +
		"x 10\nfinally lazy\ndefer lazy\n" +
		"finally ret\ndefer ret\n1\n" +
		"finally throw\ndefer throw\ncaught boom\n" +
		"finally fault\ndefer fault\ncaught fault\n" +
		"11\nfinally i\ndefer i\nfinally o\ndefer o\n" +
		"x 1\ndonor finally cm\ndonor defer cm\nx 10\ndonor method defer\n" +
		"1\nend\n"
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output %q, want %q", vm, want)
	}
}
