package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testRunTraceDonor = `module rundonor;
import test;
export let seen = [] as list<string>;
export func note(string at): void {
    try { throw ValueError("n"); } catch (Error e) {
        seen.push(at + ": " + (e.stackTrace().frames().map((any f) => f.toString()) as list<string>).join(" | "));
    }
}
export class Far extends test.Test {
    func setup(): void { note("far setup"); }
    @test
    func caught(): void { note("far caught"); }
    @test
    func fails(): void { this.assertEquals(1, 2); }
}
export func runIt(any cls): any {
    return test.run(cls, {});
}
`

const testRunTraceProgram = `import io;
import async;
import test;
import rundonor;
class Near extends test.Test {
    func setup(): void { rundonor.note("setup"); }
    func teardown(): void { rundonor.note("teardown"); }
    func rows(): list<list<int>> { rundonor.note("rows"); return [[1], [2]]; }
    static func srows(): list<list<int>> { rundonor.note("static rows"); return [[3]]; }
    @test
    func caught(): void { rundonor.note("caught"); }
    @test
    @cases("rows")
    func table(int n): void { rundonor.note("table"); this.assertEquals(1, n); }
    @test
    @cases("srows")
    func stable(int n): void { rundonor.note("stable"); }
    @test
    func fails(): void { this.assertEquals(1, 2); }
    @test
    func throws(): void { [1].map((int x) => x // 0); }
    @test
    async func waits(): void { rundonor.note("async"); }
    @test
    func nested(): void { test.run(Inner, {}); }
}
class Inner extends test.Test {
    @test
    func in(): void { rundonor.note("inner"); }
    @test
    func inFails(): void { this.assertTrue(false); }
}
class Built extends test.Test {
    func Built() { parent(); rundonor.note("constructor"); }
    @test
    func ok(): void { this.assertTrue(true); }
}
class Broken extends test.Test {
    func Broken() { parent(); throw ValueError("no"); }
    @test
    func ok(): void { this.assertTrue(true); }
}
class Runner {
    func go(any cls): any { return test.run(cls, {}); }
    static func sgo(any cls): any { return test.run(cls, {}); }
}
func show(string how, any r): void {
    io.println("== " + how);
    for (s in rundonor.seen) { io.println(s); }
    while (rundonor.seen.length() > 0) { rundonor.seen.pop(); }
    io.println("${r}");
}
func plain(any cls): any { return test.run(cls, {}); }
for (c in [Near, Inner, Built, Broken, rundonor.Far]) {
    let n = "${c}";
    show(n + " top", test.run(c, {}));
    show(n + " func", plain(c));
    show(n + " method", Runner().go(c));
    show(n + " static", Runner.sgo(c));
    show(n + " module", rundonor.runIt(c));
    let f = () => test.run(c, {});
    show(n + " closure", f());
    show(n + " map", [1].map((int i) => test.run(c, {})));
    let t = async.run(() => plain(c));
    show(n + " task", await t);
}
`

const detachedTraceDonor = `module bodydonor;
export func note(string at): string {
    try { throw ValueError("n"); } catch (Error e) {
        return at + ": " + (e.stackTrace().frames().map((any f) => f.toString()) as list<string>).join(" | ");
    }
}
export func call(any f): any { return f(); }
export class Obj { func go(any f): any { return f(); } }
`

const detachedTraceProgram = `import io;
import async;
import bodydonor;
class Near {
    async func waits(): string { return bodydonor.note("async method"); }
    func sync(): string { return bodydonor.note("sync"); }
}
async func afn(): string { return bodydonor.note("async func"); }
func cb(): string { return bodydonor.note("back in"); }
func main(): void {
    io.println(await Near().waits());
    io.println(await afn());
    io.println(await async.run(() => bodydonor.note("async.run")));
    io.println(bodydonor.call(cb));
    io.println(bodydonor.call(() => bodydonor.note("lambda")));
    io.println(bodydonor.call(() => Near().sync()));
    io.println(bodydonor.Obj().go(cb));
}
main();
func gen(): generator<string> { yield bodydonor.note("gen 1"); yield bodydonor.note("gen 2"); }
func drain(): void { for (g in gen()) { io.println(g); } }
drain();
class D { func ~D() { io.println(bodydonor.note("destructor")); } }
func scoped(): void { let d = D(); d = null as any; }
class Str { func __string(): string { return bodydonor.note("dunder"); } }
func str(): void { io.println("${Str()}"); io.println(Str() as string); }
str();
io.println(await async.run(() => { let s = Str(); return "${s}"; }));
func deep(int n): string { if (n == 0) { return bodydonor.note("deep"); } return bodydonor.call(() => deep(n - 1)) as string; }
io.println(deep(3));
func esc(): void { throw ValueError("escape"); }
func tr(any f): void { try { f(); } catch (Error e) { io.println("esc: " + (e.stackTrace().frames().map((any x) => x.toString()) as list<string>).join(" | ")); } }
tr(() => bodydonor.call(esc));
tr(() => bodydonor.call(() => bodydonor.call(esc)));
async func aesc(): void { bodydonor.call(esc); }
tr(() => await aesc());
func rethrow(): void { try { bodydonor.call(esc); } catch (Error e) { throw e; } }
tr(() => bodydonor.call(rethrow));
tr(rethrow);
func egen(): generator<int> { yield 1; bodydonor.call(esc); }
func eat(): void { for (g in egen()) { } }
tr(eat);
tr(() => bodydonor.call(eat));
async func aown(): void { esc(); }
tr(() => await aown());
async func anest(): void { await aesc(); }
tr(() => await anest());
tr(() => bodydonor.call(() => await anest()));
func rt(): void { [1].map((int x) => x // (x - x)); }
async func art(): void { bodydonor.call(rt); }
tr(() => await art());
tr(() => await async.all([aesc()]));
tr(() => { let t = aesc(); try { await t; } catch (Error e) { throw e; } });
`

const detachedTraceWant = `async method: at note (bodydonor.gb:3) | at Near.waits (line 5) | at <top level>
async func: at note (bodydonor.gb:3) | at afn (line 8) | at <top level>
async.run: at note (bodydonor.gb:3) | at <closure> (line 13) | at <top level>
back in: at note (bodydonor.gb:3) | at cb (line 9) | at call (bodydonor.gb:7) | at main (line 14) | at <top level> (line 19)
lambda: at note (bodydonor.gb:3) | at <closure> (line 15) | at call (bodydonor.gb:7) | at main (line 15) | at <top level> (line 19)
sync: at note (bodydonor.gb:3) | at Near.sync (line 6) | at <closure> (line 16) | at call (bodydonor.gb:7) | at main (line 16) | at <top level> (line 19)
back in: at note (bodydonor.gb:3) | at cb (line 9) | at Obj.go (bodydonor.gb:8) | at main (line 17) | at <top level> (line 19)
gen 1: at note (bodydonor.gb:3) | at gen (line 20) | at <top level>
gen 2: at note (bodydonor.gb:3) | at gen (line 20) | at <top level>
dunder: at note (bodydonor.gb:3) | at Str.__string (line 25) | at str (line 26) | at <top level> (line 27)
dunder: at note (bodydonor.gb:3) | at Str.__string (line 25) | at str (line 26) | at <top level> (line 27)
dunder: at note (bodydonor.gb:3) | at Str.__string (line 25) | at <closure> (line 28) | at <top level>
deep: at note (bodydonor.gb:3) | at deep (line 29) | at <closure> (line 29) | at call (bodydonor.gb:7) | at deep (line 29) | at <closure> (line 29) | at call (bodydonor.gb:7) | at deep (line 29) | at <closure> (line 29) | at call (bodydonor.gb:7) | at deep (line 29) | at <top level> (line 30)
esc: at esc (line 31) | at call (bodydonor.gb:7) | at <closure> (line 33) | at tr (line 32) | at <top level> (line 33)
esc: at esc (line 31) | at call (bodydonor.gb:7) | at <closure> (line 34) | at call (bodydonor.gb:7) | at <closure> (line 34) | at tr (line 32) | at <top level> (line 34)
esc: at esc (line 31) | at call (bodydonor.gb:7) | at aesc (line 35) | at <closure> (line 36) | at tr (line 32) | at <top level> (line 36)
esc: at esc (line 31) | at call (bodydonor.gb:7) | at rethrow (line 37) | at call (bodydonor.gb:7) | at <closure> (line 38) | at tr (line 32) | at <top level> (line 38)
esc: at esc (line 31) | at call (bodydonor.gb:7) | at rethrow (line 37) | at tr (line 32) | at <top level> (line 39)
esc: at esc (line 31) | at call (bodydonor.gb:7) | at egen (line 40) | at eat (line 41) | at tr (line 32) | at <top level> (line 42)
esc: at esc (line 31) | at call (bodydonor.gb:7) | at egen (line 40) | at eat (line 41) | at call (bodydonor.gb:7) | at <closure> (line 43) | at tr (line 32) | at <top level> (line 43)
esc: at esc (line 31) | at aown (line 44) | at <closure> (line 45) | at tr (line 32) | at <top level> (line 45)
esc: at esc (line 31) | at call (bodydonor.gb:7) | at aesc (line 35) | at anest (line 46) | at <closure> (line 47) | at tr (line 32) | at <top level> (line 47)
esc: at esc (line 31) | at call (bodydonor.gb:7) | at aesc (line 35) | at anest (line 46) | at <closure> (line 48) | at call (bodydonor.gb:7) | at <closure> (line 48) | at tr (line 32) | at <top level> (line 48)
esc: at <closure> (line 49) | at rt (line 49) | at call (bodydonor.gb:7) | at art (line 50) | at <closure> (line 51) | at tr (line 32) | at <top level> (line 51)
esc: at esc (line 31) | at call (bodydonor.gb:7) | at aesc (line 35) | at <closure> (line 52) | at tr (line 32) | at <top level> (line 52)
esc: at esc (line 31) | at call (bodydonor.gb:7) | at aesc (line 35) | at <closure> (line 53) | at tr (line 32) | at <top level> (line 53)
`

func TestParityTestRunTracesIncludeTheCaller(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rundonor.gb"), []byte(testRunTraceDonor), 0o644); err != nil {
		t.Fatal(err)
	}

	ev, vm := parityOutputsModulesDir(t, dir, testRunTraceProgram)

	if ev != vm {
		t.Errorf("evaluator:\n%s\nvm:\n%s", ev, vm)
	}
	for _, want := range []string{
		"static rows: at note (rundonor.gb:5) | at Near.srows (line 9) | at plain (line 53) | at <top level> (line 57)\n",
		"async: at note (rundonor.gb:5) | at Near.waits (line 23) | at <top level>\n",
		"constructor: at note (rundonor.gb:5) | at Built.Built (line 34) | at Runner.go (line 44) | at <top level> (line 58)\n",
		"inner: at note (rundonor.gb:5) | at Inner.in (line 29) | at Near.nested (line 25) | at runIt (rundonor.gb:17) | at <top level> (line 60)\n",
		"far caught: at note (rundonor.gb:5) | at Far.caught (rundonor.gb:12) | at runIt (rundonor.gb:17) | at <top level> (line 60)\n",
	} {
		if !strings.Contains(vm, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestParityCaughtTracesInDetachedAndReenteredBodies(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bodydonor.gb"), []byte(detachedTraceDonor), 0o644); err != nil {
		t.Fatal(err)
	}

	ev, vm := parityOutputsModulesDir(t, dir, detachedTraceProgram)

	if ev != detachedTraceWant || vm != detachedTraceWant {
		t.Errorf("evaluator:\n%s\nvm:\n%s", ev, vm)
	}
}
