package bytecode_test

import "testing"

func TestAwaitInAGenerator_StopsWithTheTaskSteppingIt(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"ticking.gb": `module ticking;
import async;
import async.channel as channel;
import async.sync as sync;

export let started = channel.Channel<int>(64);
export let report = channel.Channel<string>(64);
export let never = channel.Channel<int>(0);
export let lock = sync.Mutex();
init { lock.lock(); }

export class Source {
    func ticks(int waits): generator<int> {
        defer report.trySend("generator deferred");
        try {
            for (i in 1..3) {
                if (i > waits) { started.trySend(i); await async.run(func(): any { return never.recv(); }); }
                await async.sleep(0);
                yield i;
            }
        } catch (CancelledError e) {
            report.trySend("generator cancelled");
            throw e;
        }
    }
}
export func locked(): generator<int> {
    started.trySend(1);
    try { lock.lock(); } catch (CancelledError e) { report.trySend("lock cancelled"); throw e; }
    yield 1;
}
export func cleaning(): generator<int> {
    try { yield 1; yield 2; } finally {
        try { await async.sleep(0); report.trySend("cleanup awaited"); } catch (CancelledError e) { report.trySend("cleanup cancelled"); }
    }
}
`}, `import async;
import async.channel as channel;
import io;
import ticking;

class Sub extends ticking.Source { }
func through(generator<int> source): generator<int> { for (v in source) { yield v; } }
func cancelled(string label, callable body): void {
    let ended = channel.Channel<bool>(1);
    let job = async.run(func(): void {
        defer ended.trySend(true);
        try { body(); ticking.report.trySend("finished"); } catch (CancelledError e) { ticking.report.trySend("task cancelled"); }
    });
    ticking.started.recv();
    job.cancel();
    ended.recv();
    let seen = [];
    while (true) { let line = ticking.report.tryRecv(); if (line == null) { break; } seen.push(line); }
    io.println("${label}: ${seen}");
}
let gate = channel.Channel<int>(0);
func pause(): void { ticking.started.trySend(1); try { gate.recv(); } catch (CancelledError e) { } }

cancelled("during the await", func(): void { for (v in Sub().ticks(1)) { } });
cancelled("through other generators", func(): void { for (v in (x for x in through(Sub().ticks(1)))) { } });
cancelled("between two steps", func(): void { let g = Sub().ticks(3); g.next(); pause(); g.next(); });
let ofMain = Sub().ticks(3);
ofMain.next();
cancelled("started outside a task", func(): void { ofMain.next(); pause(); ofMain.next(); });
let ofTask = Sub().ticks(3);
let starter = async.run(func(): int { return ofTask.next(); });
await starter;
cancelled("started by another task", func(): void { ofTask.next(); pause(); ofTask.next(); });
cancelled("at a lock", func(): void { for (v in ticking.locked()) { } });
cancelled("in its cleanup", func(): void { for (v in ticking.cleaning()) { pause(); break; } });
let kept = Sub().ticks(3);
cancelled("starter cancelled", func(): void { kept.next(); pause(); });
io.println("${kept.next()} ${kept.next()}");
`)
	want := `during the await: ["generator cancelled", "generator deferred", "task cancelled"]
through other generators: ["generator cancelled", "generator deferred", "task cancelled"]
between two steps: ["generator cancelled", "generator deferred", "task cancelled"]
started outside a task: ["generator cancelled", "generator deferred", "task cancelled"]
started by another task: ["generator cancelled", "generator deferred", "task cancelled"]
at a lock: ["lock cancelled", "task cancelled"]
in its cleanup: ["cleanup cancelled", "finished"]
starter cancelled: ["finished"]
2 3
`
	if ev != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
