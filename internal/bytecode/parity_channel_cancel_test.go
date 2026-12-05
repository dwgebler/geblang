package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const channelCancelDonor = `module chancanceldonor;
import async.channel as ch;
export func take(ch.Channel<int> c): ?int { return c.recv(); }
`

func TestParityChannelOperationsAreCancellationPoints(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "chancanceldonor.gb"), []byte(channelCancelDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import async;
import async.channel as ch;
import async.sync as sync;
import async.atomic as atomic;
import async.tasks as tasks;
import store;
import chancanceldonor;

func afterCancel(callable op): string {
    let ready = atomic.AtomicBool(false);
    let outcome = store.Store();
    let exited = sync.WaitGroup();
    exited.add(1);
    let worker = async.run(func(): void {
        defer exited.done();
        while (!ready.load()) {}
        try { outcome.set("r", "${op()}"); }
        catch (CancelledError e) { outcome.set("r", "cancelled"); }
        catch (Error e) { outcome.set("r", "${typeof(e)}: ${e.message}"); }
    });
    async.cancel(worker);
    ready.store(true);
    exited.wait();
    return outcome.get("r") as string;
}

func whileBlocked(callable op): string {
    let outcome = store.Store();
    let started = sync.WaitGroup();
    let exited = sync.WaitGroup();
    started.add(1);
    exited.add(1);
    let worker = async.run(func(): void {
        defer exited.done();
        started.done();
        try { outcome.set("r", "${op()}"); }
        catch (CancelledError e) { outcome.set("r", "cancelled"); }
    });
    started.wait();
    async.cancel(worker);
    exited.wait();
    return outcome.get("r") as string;
}

let full = ch.Channel<int>(1);
full.send(7);
let roomy = ch.Channel<int>(1);
let empty = ch.Channel<int>(0);
let closed = ch.Channel<int>(1);
closed.close();
io.println(afterCancel(func(): any { roomy.send(1); return "sent"; }));
io.println(afterCancel(func(): any { return full.recv(); }));
io.println(afterCancel(func(): any { return chancanceldonor.take(full); }));
io.println(afterCancel(func(): any { for (v in full) { return v; } return "ended"; }));
io.println(afterCancel(func(): any {
    select {
        case let v = full.recv(): { return v; }
        default: { return "default"; }
    }
    return "none";
}));
io.println(afterCancel(func(): any { return closed.recv(); }));
io.println(afterCancel(func(): any { closed.send(1); return "sent"; }));
io.println(afterCancel(func(): any { return closed.trySend(1); }));
io.println(afterCancel(func(): any { return roomy.trySend(5); }));
io.println(afterCancel(func(): any { return roomy.tryRecv(); }));
io.println("${full.tryRecv()} ${roomy.tryRecv()}");
full.send(8);
io.println(whileBlocked(func(): any { return empty.recv(); }));
io.println(whileBlocked(func(): any { empty.send(1); return "sent"; }));
io.println(whileBlocked(func(): any { full.send(2); return "sent"; }));
io.println(whileBlocked(func(): any { return chancanceldonor.take(empty); }));
io.println(whileBlocked(func(): any { for (v in empty) { return v; } return "ended"; }));
io.println(whileBlocked(func(): any {
    select {
        case let v = empty.recv(): { return v; }
        case full.send(3): { return "sent"; }
    }
    return "none";
}));
io.println("${empty.trySend(4)} ${full.tryRecv()} ${full.tryRecv()}");
int lost = 0;
for (int round in range(1, 50)) {
    let c = ch.Channel<int>(1);
    let got = store.Store();
    let started = sync.WaitGroup();
    let exited = sync.WaitGroup();
    started.add(1);
    exited.add(1);
    let worker = async.run(func(): void {
        defer exited.done();
        started.done();
        try { got.set("v", c.recv()); } catch (CancelledError e) { got.set("v", -1); }
    });
    started.wait();
    async.cancel(worker);
    c.send(round);
    exited.wait();
    if (got.get("v") != -1 || c.tryRecv() != round) { lost += 1; }
}
io.println("lost ${lost}");
let stopped = atomic.AtomicInt(0);
let mapExited = sync.WaitGroup();
mapExited.add(2);
try {
    tasks.map([1, 2, 3], func(int n): int {
        if (n == 1) { throw ValueError("first"); }
        try { return empty.recv() as int; }
        catch (CancelledError e) { stopped.add(1); throw e; }
        finally { mapExited.done(); }
    });
} catch (ValueError e) { io.println("map ${e.message}"); }
mapExited.wait();
io.println("stopped ${stopped.load()}");
`)
	want := "cancelled\ncancelled\ncancelled\ncancelled\ncancelled\ncancelled\ncancelled\n" +
		"RuntimeError: send on closed channel\ntrue\n5\n7 null\n" +
		"cancelled\ncancelled\ncancelled\ncancelled\ncancelled\ncancelled\n" +
		"false 8 null\nlost 0\nmap first\nstopped 2\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
