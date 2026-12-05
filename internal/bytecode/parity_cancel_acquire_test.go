package bytecode_test

import "testing"

func TestParityCancelledTaskTakesNoPermit(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import async;
import async.channel as ch;
import async.sync as sync;
import async.atomic as atomic;

func proceeded(callable op): int {
    int count = 0;
    for (int round in range(1, 100)) {
        let go = atomic.AtomicBool(false);
        let finished = ch.Channel<string>(1);
        let worker = async.run(func(): void {
            while (!go.load()) {
            }
            try {
                op();
                finished.trySend("proceeded");
            } catch (CancelledError e) {
                finished.trySend("cancelled");
            }
        });
        async.cancel(worker);
        go.store(true);
        if (finished.recv() == "proceeded") {
            count += 1;
        }
    }
    return count;
}

let gate = sync.Semaphore(1);
io.println("semaphore ${proceeded(func(): void { gate.acquire(); gate.release(); })} ${gate.tryAcquire()}");
let m = sync.Mutex();
io.println("mutex ${proceeded(func(): void { m.lock(); m.unlock(); })} ${m.tryLock()}");
let wg = sync.WaitGroup();
io.println("waitgroup ${proceeded(func(): void { wg.wait(); })}");
`)
	want := "semaphore 0 true\nmutex 0 true\nwaitgroup 0\n"
	if ev != want {
		t.Fatalf("evaluator output %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output %q, want %q", vm, want)
	}
}
