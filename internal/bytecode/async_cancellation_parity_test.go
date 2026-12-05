package bytecode_test

import "testing"

func TestParityCancelledTasksStopAtAwait(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import async;
import async.sync as sync;
import store;
let log = store.Store();
log.set("after", false);
log.set("slow", false);
let jobAtAwait = sync.WaitGroup();
let jobStopped = sync.WaitGroup();
jobAtAwait.add(1);
jobStopped.add(1);
let job = async.run(func(): string {
    try {
        jobAtAwait.done();
        await async.sleep(60000);
        log.set("after", true);
        return "finished";
    } catch (CancelledError e) {
        return "caught ${e.message}";
    } finally {
        log.set("finally", true);
        jobStopped.done();
    }
});
jobAtAwait.wait();
job.cancel();
try { await job; } catch (RuntimeError e) { io.println("${typeof(e)}: ${e.message}"); }
jobStopped.wait();
let slowAtAwait = sync.WaitGroup();
let slowStopped = sync.WaitGroup();
slowAtAwait.add(1);
slowStopped.add(1);
let slow = async.run(func(): void {
    try {
        slowAtAwait.done();
        await async.sleep(60000);
        log.set("slow", true);
    } finally {
        slowStopped.done();
    }
});
slowAtAwait.wait();
let failing = async.run(func(): void { throw ValueError("boom"); });
try { await async.all([slow, failing]); } catch (ValueError e) { io.println("all: ${e.message}"); }
slowStopped.wait();
io.println([log.get("after"), log.get("finally"), log.get("slow"), slow.cancelled]);
`)
	want := "CancelledError: task cancelled\nall: boom\n[false, true, false, true]\n"
	if ev != want || vm != want {
		t.Fatalf("cancellation:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
