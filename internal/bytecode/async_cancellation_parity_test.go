package bytecode_test

import "testing"

func TestParityCancelledTasksStopAtAwait(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import async;
import store;
let log = store.Store();
log.set("after", false);
log.set("slow", false);
let job = async.run(func(): string {
    try {
        await async.sleep(300);
        log.set("after", true);
        return "finished";
    } catch (CancelledError e) {
        return "caught ${e.message}";
    } finally {
        log.set("finally", true);
    }
});
await async.sleep(30);
job.cancel();
try { await job; } catch (RuntimeError e) { io.println("${typeof(e)}: ${e.message}"); }
let slow = async.run(func(): void { await async.sleep(300); log.set("slow", true); });
let failing = async.run(func(): void { throw ValueError("boom"); });
try { await async.all([slow, failing]); } catch (ValueError e) { io.println("all: ${e.message}"); }
await async.sleep(400);
io.println([log.get("after"), log.get("finally"), log.get("slow"), slow.cancelled]);
`)
	want := "CancelledError: task cancelled\nall: boom\n[false, true, false, true]\n"
	if ev != want || vm != want {
		t.Fatalf("cancellation:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
