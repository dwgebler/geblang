package bytecode_test

import "testing"

const bridgeHostXmod = `module bhxmod;
export func apply(any fn, any x): any { return fn(x); }
`

const bridgeHostDonor = `module bhdonor;
import bhxmod;
let saved = [];
let fns = [];
class Wrap { any n; func Wrap(any n) { this.n = n; } func call(any a, any b): any { return (this.n)(a, b); } }
export func keep(any next): any { saved.push(next); return next; }
export func wrap(any next): any { return Wrap(next).call; }
export func stash(any f): void { fns.push(f); }
export func invokeSaved(int x): any { return saved[0](x); }
export async func direct(any go, any done): void {
    go.recv();
    try { done.send("got ${saved[0](1)}"); } catch (Error e) { done.send("err"); }
}
export async func hosted(any go, any done): void {
    go.recv();
    try { done.send("got ${bhxmod.apply(fns[0], 1)}"); } catch (Error e) { done.send("err"); }
}
export async func directOnce(): string {
    try { return "got ${saved[0](1)}"; } catch (Error e) { return "err"; }
}
export async func hostedOnce(): string {
    try { return "got ${bhxmod.apply(fns[0], 1)}"; } catch (Error e) { return "err"; }
}
`

const bridgeHostClass = `import io;
import async.channel as ch;
from bhdonor import keep, wrap, stash, invokeSaved, direct, hosted, directOnce, hostedOnce;
class Acc {
    int id;
    func Acc(int id) { this.id = id; }
    @keep func m(int x): int { return x + this.id; }
    @wrap func parkDirect(any go, any done): any { go.send(1); return done.recv(); }
    @wrap func parkHosted(any go, any done): any { stash(invokeSaved); go.send(1); return done.recv(); }
}
let a = Acc(5);
io.println(a.m(1));
`

func bridgeHostOutputs(t *testing.T, body string) (string, string) {
	t.Helper()
	modules := map[string]string{"bhxmod.gb": bridgeHostXmod, "bhdonor.gb": bridgeHostDonor}
	return parityModuleOutputs(t, modules, bridgeHostClass+body)
}

func TestBridgedRawMethodWithoutHostIgnoresBridgeReceiverOnBothBackends(t *testing.T) {
	ev, vm := bridgeHostOutputs(t, `let go = ch.Channel<int>(1);
let done = ch.Channel<string>(1);
let t = direct(go, done);
io.println(a.parkDirect(go, done));
await t;
`)
	if ev != vm || ev != "6\nerr\n" {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}

func TestBridgedCrossModuleCallHostedByTaskIgnoresBridgeReceiverOnBothBackends(t *testing.T) {
	ev, vm := bridgeHostOutputs(t, `let go = ch.Channel<int>(1);
let done = ch.Channel<string>(1);
let t = hosted(go, done);
io.println(a.parkHosted(go, done));
await t;
`)
	if ev != vm || ev != "6\nerr\n" {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}

func TestBridgedCallsFromTasksDuringDecoratedCallsOnBothBackends(t *testing.T) {
	body := `stash(invokeSaved);
let tasks = [];
for (i in range(1, 60)) {
    tasks.push(directOnce());
    tasks.push(hostedOnce());
    a.m(i);
}
let errs = 0;
for (t in tasks) {
    if ((await t) == "err") { errs = errs + 1; }
}
io.println("tasks ${tasks.length()} errs ${errs}");
`
	for round := 0; round < 3; round++ {
		ev, vm := bridgeHostOutputs(t, body)
		if ev != vm || ev != "6\ntasks 120 errs 120\n" {
			t.Fatalf("round %d: evaluator=%q\nvm=%q", round, ev, vm)
		}
	}
}

const bridgeHostGenDonor = `module bhgendonor;
class Twice { any n; func Twice(any n) { this.n = n; } func call(int x): int { return (this.n)(x) * 2; } }
export func twice(any next): any { return Twice(next).call; }
export async func later(any fn, int x): int { return fn(x); }
`

func TestBridgedDecoratedCallsFromTasksWhileIteratingGeneratorOnBothBackends(t *testing.T) {
	source := `import io;
from bhgendonor import twice, later;
class Acc {
    int id;
    func Acc(int id) { this.id = id; }
    @twice func scaled(int x): int { return x + this.id; }
    func values(int n): generator<int> {
        for (i in range(0, n)) { yield this.scaled(i); }
    }
}
let a = Acc(1000);
let tasks = [];
let sum = 0;
for (v in a.values(40)) {
    tasks.push(later(a.scaled, v));
    sum = sum + v;
}
let total = 0;
for (t in tasks) { total = total + (await t); }
io.println("sum ${sum} total ${total}");
`
	modules := map[string]string{"bhgendonor.gb": bridgeHostGenDonor}
	want := "sum 83640 total 249280\n"
	for round := 0; round < 3; round++ {
		ev, vm := parityModuleOutputs(t, modules, source)
		if ev != vm || ev != want {
			t.Fatalf("round %d: evaluator=%q\nvm=%q\nwant=%q", round, ev, vm, want)
		}
	}
}
