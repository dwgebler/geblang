package bytecode_test

import "testing"

func TestParitySemaphoreAcquireStopsOnCancel(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import async;
import async.sync as sync;
import sys;
let gate = sync.Semaphore(1);
gate.acquire();
let waiter = async.run(func(): string {
    gate.acquire();
    return "acquired";
});
sys.sleep(30);
async.cancel(waiter);
try { io.println(await waiter); } catch (CancelledError e) { io.println("cancelled"); }
gate.release();
sys.sleep(30);
io.println(gate.tryAcquire());
`)
	want := "cancelled\ntrue\n"
	if ev != want || vm != want {
		t.Fatalf("semaphore cancel:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
