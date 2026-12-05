package bytecode_test

import "testing"

func TestParityCancelledTaskStopsAtAwaitOfPlainValue(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import async;
import async.sync as sync;
import store;
let st = store.Store();
st.set("op", "running");
st.set("native", "running");
let looping = sync.WaitGroup();
let stopped = sync.WaitGroup();
looping.add(2);
stopped.add(2);
let job = async.run(func(): void {
    try {
        int i = 0;
        while (i < 100000000) {
            i = i + (await 1);
            if (i == 1) { looping.done(); }
        }
        st.set("op", "ran away");
    } catch (CancelledError e) {
        st.set("op", "stopped: ${e.message}");
    } finally {
        stopped.done();
    }
});
let job2 = async.run(func(): void {
    try {
        int i = 0;
        while (i < 100000000) {
            i = i + (async.await(1) as int);
            if (i == 1) { looping.done(); }
        }
        st.set("native", "ran away");
    } catch (CancelledError e) {
        st.set("native", "stopped");
    } finally {
        stopped.done();
    }
});
looping.wait();
job.cancel();
job2.cancel();
stopped.wait();
io.println([st.get("op"), st.get("native"), await 5]);
`)
	want := "[\"stopped: task cancelled\", \"stopped\", 5]\n"
	if ev != want || vm != want {
		t.Fatalf("await plain value after cancel:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
