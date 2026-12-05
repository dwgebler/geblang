package bytecode_test

import "testing"

func TestParitySemaphoreAcquireStopsOnCancel(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import async;
import async.sync as sync;
let gate = sync.Semaphore(1);
gate.acquire();
let started = sync.WaitGroup();
let stopped = sync.WaitGroup();
started.add(1);
stopped.add(1);
let waiter = async.run(func(): string {
    try {
        started.done();
        gate.acquire();
        return "acquired";
    } finally {
        stopped.done();
    }
});
started.wait();
async.cancel(waiter);
try { io.println(await waiter); } catch (CancelledError e) { io.println("cancelled"); }
stopped.wait();
gate.release();
io.println(gate.tryAcquire());
`)
	want := "cancelled\ntrue\n"
	if ev != want || vm != want {
		t.Fatalf("semaphore cancel:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
