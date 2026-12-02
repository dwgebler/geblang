package bytecode_test

import "testing"

const bridgeUnhostedDonor = `module budonor;
let saved = [];
let latest = [];
class Wrap { any n; func Wrap(any n) { this.n = n; } func call(any a, any b): any { return (this.n)(a, b); } }
export func keep(any next): any { saved.push(next); return next; }
export func wrap(any next): any { return Wrap(next).call; }
export func stashLatest(any f): void { if (latest.length() == 0) { latest.push(f); } else { latest[0] = f; } }
export func invokeSaved(int x): any { return saved[0](x); }
export async func stashedCall(any go, any done): void {
    go.recv();
    try { done.send("got ${latest[0](1)}"); } catch (Error e) { done.send("err"); }
}
export async func stashedNamedCall(any go, any done): void {
    go.recv();
    try { done.send("got ${latest[0](x: 1)}"); } catch (Error e) { done.send("err"); }
}
export async func stashedOnce(): string {
    try { return "got ${latest[0](1)}"; } catch (Error e) { return "err"; }
}
`

const bridgeUnhostedClass = `import io;
import async.channel as ch;
from budonor import keep, wrap, stashLatest, invokeSaved, stashedCall, stashedNamedCall, stashedOnce;
class Acc {
    int id;
    func Acc(int id) { this.id = id; }
    @keep func m(int x): int { return x + this.id; }
    @wrap func parkFn(any go, any done): any { stashLatest(invokeSaved); go.send(1); return done.recv(); }
    @wrap func parkClosure(any go, any done): any { stashLatest((int x) => invokeSaved(x)); go.send(1); return done.recv(); }
    @wrap func parkOwnClosure(any go, any done): any { stashLatest((int x) => x + this.id); go.send(1); return done.recv(); }
}
let a = Acc(5);
io.println(a.m(1));
let go = ch.Channel<int>(1);
let done = ch.Channel<string>(1);
`

func bridgeUnhostedOutputs(t *testing.T, body string) (string, string) {
	t.Helper()
	return parityModuleOutputs(t, map[string]string{"budonor.gb": bridgeUnhostedDonor}, bridgeUnhostedClass+body)
}

func TestBridgedFunctionCalledFromUnhostedTaskIgnoresBridgeReceiverOnBothBackends(t *testing.T) {
	ev, vm := bridgeUnhostedOutputs(t, `let t = stashedCall(go, done);
io.println(a.parkFn(go, done));
await t;
t = stashedNamedCall(go, done);
io.println(a.parkFn(go, done));
await t;
`)
	if ev != vm || ev != "6\nerr\nerr\n" {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}

func TestBridgedClosureCalledFromUnhostedTaskIgnoresBridgeReceiverOnBothBackends(t *testing.T) {
	ev, vm := bridgeUnhostedOutputs(t, `let t = stashedCall(go, done);
io.println(a.parkClosure(go, done));
await t;
t = stashedCall(go, done);
io.println(a.parkOwnClosure(go, done));
await t;
`)
	if ev != vm || ev != "6\nerr\ngot 6\n" {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}

func TestBridgedFunctionCalledFromManyUnhostedTasksOnBothBackends(t *testing.T) {
	body := `stashLatest(invokeSaved);
let tasks = [];
for (i in range(1, 60)) {
    tasks.push(stashedOnce());
    a.m(i);
}
let errs = 0;
for (t in tasks) {
    if ((await t) == "err") { errs = errs + 1; }
}
io.println("tasks ${tasks.length()} errs ${errs}");
`
	for round := 0; round < 3; round++ {
		ev, vm := bridgeUnhostedOutputs(t, body)
		if ev != vm || ev != "6\ntasks 60 errs 60\n" {
			t.Fatalf("round %d: evaluator=%q\nvm=%q", round, ev, vm)
		}
	}
}
