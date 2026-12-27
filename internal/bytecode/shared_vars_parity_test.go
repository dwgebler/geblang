package bytecode_test

import (
	"fmt"
	"strings"
	"testing"
)

// writeSites declares variables and one writer in every kind of function; each writes, lets the caller look, then says what it finds.
const writeSites = `
int whole = 0;
string text = "none";
any mixed = null;
list<int> items = [];
dict<string, int> table = {};
EXPORT func look(): string { return "${whole} ${text} ${mixed} ${items} ${table}"; }
EXPORT func set(int v): void { whole = v; text = "s${v}"; mixed = v % 2 == 0 ? v : "odd"; items = [v]; table = {"k": v}; }
func pause(any started, any go): string { started.send(1); go.recv(); return look(); }
func plain(int v, any started, any go): string { whole = v; text = "s${v}"; mixed = v % 2 == 0 ? v : "odd"; items = [v]; table = {"k": v}; return pause(started, go); }
class Base {
    func method(int v, any started, any go): string { whole = v; text = "s"; text += "${v}"; mixed = v % 2 == 0 ? v : "odd"; items = [v]; table = {"k": v}; return pause(started, go); }
    static func fixed(int v, any started, any go): string { whole = 0; whole += v; text = "s${v}"; mixed = v % 2 == 0 ? v : "odd"; items = []; items.push(v); table = {}; table["k"] = v; return pause(started, go); }
}
class Child extends Base {}
func steps(int v, any started, any go): generator<string> { whole = v - 1; yield "skip"; whole++; text = "s${v}"; mixed = v % 2 == 0 ? v : "odd"; items = [v]; table = {"k": v}; yield pause(started, go); }
async func later(int v, any started, any go): string { return plain(v, started, go); }
EXPORT func sites(): list<any> {
    let closure = func(int v, any started, any go): string { whole = v; text = "s${v}"; mixed = v % 2 == 0 ? v : "odd"; items = [v]; table = {"k": v}; return pause(started, go); };
    return [
        ["function", plain], ["method", Base().method], ["inherited method", Child().method], ["static", Base.fixed], ["inherited static", Child.fixed],
        ["closure", closure], ["generator", func(int v, any started, any go): string { for (x in steps(v, started, go)) { if (x != "skip") { return x; } } return "ended"; }],
        ["async function", func(int v, any started, any go): string { return async.await(later(v, started, go)) as string; }],
        ["nested task", func(int v, any started, any go): string { return async.await(async.run(func(): string { return closure(v, started, go); })) as string; }]
    ];
}
`

const driveSites = `
func drive(string where, list<any> found, callable look, callable set): void {
    let started = ch.Channel<int>(0);
    let go = ch.Channel<int>(0);
    for (site in found) {
        set(0);
        let writer = site[1];
        let t = async.run(func(): any { return writer(5, started, go); });
        started.recv();
        io.println("${where} ${site[0]}: ${look()}");
        let other = async.run(func(): any { let seen = look(); set(8); return seen; });
        io.println("  other task: ${async.await(other)}");
        io.println("  program: ${look()}");
        go.send(1);
        io.println("  writer: ${async.await(t)}");
        let same = writer;
        let again = async.run(func(): void { started.recv(); set(6); go.send(1); });
        io.println("  in the program: ${same(3, started, go)}");
        async.await(again);
    }
}
`

func TestSharedVariables_WrittenFromEveryKindOfFunction_AreSeenAtOnceByEveryone(t *testing.T) {
	module := func(name string) string {
		return "module " + name + ";\nimport async;\n" + strings.ReplaceAll(writeSites, "EXPORT", "export")
	}
	dir := writeModules(t, map[string]string{
		"sitesinner": module("sitesinner"),
		"sitesdirect": module("sitesdirect") + `import sitesinner;
export func innerSites(): list<any> { return sitesinner.sites(); }
export func innerLook(): string { return sitesinner.look(); }
export func innerSet(int v): void { sitesinner.set(v); }
`,
	})
	program := "import async;\nimport async.channel as ch;\nimport io;\nimport sitesdirect;\n" + strings.ReplaceAll(writeSites, "EXPORT", "") + driveSites + `
drive("entry", sites(), look, set);
drive("module", sitesdirect.sites(), sitesdirect.look, sitesdirect.set);
drive("module of a module", sitesdirect.innerSites(), sitesdirect.innerLook, sitesdirect.innerSet);
`
	var want strings.Builder
	for _, where := range []string{"entry", "module", "module of a module"} {
		for _, site := range []string{"function", "method", "inherited method", "static", "inherited static", "closure", "generator", "async function", "nested task"} {
			fmt.Fprintf(&want, `%s %s: 5 s5 odd [5] {"k": 5}
  other task: 5 s5 odd [5] {"k": 5}
  program: 8 s8 8 [8] {"k": 8}
  writer: 8 s8 8 [8] {"k": 8}
  in the program: 6 s6 6 [6] {"k": 6}
`, where, site)
		}
	}

	ev, vm := parityOutputsModulesDir(t, dir, program)

	if ev != want.String() {
		t.Errorf("evaluator:\n%s\nwant:\n%s", ev, want.String())
	}
	if vm != want.String() {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want.String())
	}
}

func TestSharedVariables_AroundATask_FollowEveryAssignment(t *testing.T) {
	cases := map[string]struct{ source, want string }{
		"declared after the task started": {`
let t = async.run(func(): string { go.recv(); late = late + 1; return "${late} ${lateList}"; });
int late = 5;
let lateList = [1];
go.send(1);
io.println("${async.await(t)} ${late}");
`, "6 [1] 6\n"},
		"read before its declaration": {`
let t = async.run(func(): string { try { return "${late}"; } catch (Error e) { return "error"; } });
io.println(async.await(t));
int late = 5;
io.println("${late}");
`, "error\n5\n"},
		"function using a class declared later": {`
let t = async.run(func(): int { go.recv(); return Later().n; });
class Later { int n = 3; }
go.send(1);
io.println("${async.await(t)}");
`, "3\n"},
		"deleted by a task": {`
int n = 1;
let t = async.run(func(): void { del n; started.send(1); go.recv(); });
started.recv();
try { io.println("${n}"); } catch (Error e) { io.println(e.message); }
try { n = 2; } catch (Error e) { io.println(e.message); }
go.send(1);
async.await(t);
try { io.println("${n}"); } catch (Error e) { io.println(e.message); }
`, "\"n\" is not declared\n\"n\" is not declared\n\"n\" is not declared\n"},
		"deleted by the program and declared again": {`
int n = 1;
let t = async.run(func(): string { go.recv(); return "${n}"; });
del n;
int n = 7;
go.send(1);
io.println("${async.await(t)} ${n}");
`, "7 7\n"},
		"deleted by the program": {`
int n = 1;
let t = async.run(func(): string { go.recv(); try { n = n + 1; return "kept"; } catch (Error e) { return e.message; } });
del n;
go.send(1);
io.println(async.await(t));
`, "\"n\" is not declared\n"},
		"failed task": {`
int n = 0;
let t = async.run(func(): void { n = 7; throw Error("boom"); });
try { async.await(t); } catch (Error e) { io.println("${e.message} ${n}"); }
`, "boom 7\n"},
		"cancelled task": {`
int n = 0;
let t = async.run(func(): void { n = 8; started.send(1); await async.sleep(60000); n = 9; });
started.recv();
t.cancel();
try { async.await(t); } catch (CancelledError e) { io.println("cancelled ${n}"); }
`, "cancelled 8\n"},
		"unfinished task": {`
int n = 0;
let t = async.run(func(): void { n = 4; started.send(1); go.recv(); n = 5; });
started.recv();
io.println("${n} ${t.done()}");
go.send(1);
async.await(t);
io.println("${n}");
`, "4 false\n5\n"},
		"loop bound and counter": {`
int limit = 1000000000;
int turns = 0;
let t = async.run(func(): void { while (turns < 100) {} limit = 0; });
for (int i = 0; i < limit; i++) { turns = turns + 1; }
async.await(t);
io.println("${turns >= 100} ${limit}");
`, "true 0\n"},
		"augmented assignments": {`
int n = 1; float f = 1.5f; string s = "a"; list<int> xs = [1]; bool b = false;
async.await(async.run(func(): void { n += 2; n *= 5; n--; f += 1.0f; s += "b"; xs.push(2); b = !b; xs[0] = 9; }));
n++; s += "c"; xs.push(3); f *= 2.0f;
for (i in 1..3) { s += "${i}"; xs.push(i); n += i; }
async.await(async.run(func(): void { s += "."; n -= 1; xs.push(0); }));
io.println("${n} ${f} ${s} ${xs} ${b}");
`, "20 5 abc123. [9, 2, 3, 1, 2, 3, 0] true\n"},
		"variables of a block stay new in every iteration": {`
list<any> tasks = [];
for (i in 1..3) { int x = i * 10; any y = "s"; tasks.push(async.run(func(): string { go.recv(); x = x + 1; y = [x]; return "${i} ${x} ${y}"; })); }
for (i in 1..3) { go.send(1); }
for (t in tasks) { io.println("${async.await(t)}"); }
int k = 0;
while (k < 2) { int w = k; io.println("${async.await(async.run(func(): int { w += 5; return w; }))} ${w}"); k++; }
`, "1 11 [11]\n2 21 [21]\n3 31 [31]\n5 5\n6 6\n"},
		"destructuring, catch and loop variables": {`
int a = 0; int b = 0;
async.await(async.run(func(): void { a, b = 1, 2; }));
a, b = b, a;
io.println("${a} ${b}");
for (v in [1, 2]) { let t = async.run(func(): int { return v; }); io.println("${async.await(t)}"); }
`, "2 1\n1\n2\n"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			source := "import async;\nimport async.channel as ch;\nimport io;\nlet started = ch.Channel<int>(0);\nlet go = ch.Channel<int>(0);\n" + c.source

			ev, vm := parityOutputsModulesDir(t, t.TempDir(), source)

			if ev != c.want {
				t.Errorf("evaluator: %q, want %q", ev, c.want)
			}
			if vm != c.want {
				t.Fatalf("vm: %q, want %q", vm, c.want)
			}
		})
	}
}
