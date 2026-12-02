package bytecode_test

import "testing"

func TestParityCancelledTaskStopsAtAwaitOfPlainValue(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import async;
import store;
let st = store.Store();
st.set("op", "running");
st.set("native", "running");
let job = async.run(func(): void {
    try {
        int i = 0;
        while (i < 100000000) {
            i = i + (await 1);
        }
        st.set("op", "ran away");
    } catch (CancelledError e) {
        st.set("op", "stopped: ${e.message}");
    }
});
let job2 = async.run(func(): void {
    try {
        int i = 0;
        while (i < 100000000) {
            i = i + (async.await(1) as int);
        }
        st.set("native", "ran away");
    } catch (CancelledError e) {
        st.set("native", "stopped");
    }
});
await async.sleep(20);
job.cancel();
job2.cancel();
int polls = 0;
while ((st.get("op") == "running" || st.get("native") == "running") && polls < 2000) {
    await async.sleep(5);
    polls = polls + 1;
}
io.println([st.get("op"), st.get("native"), await 5]);
`)
	want := "[\"stopped: task cancelled\", \"stopped\", 5]\n"
	if ev != want || vm != want {
		t.Fatalf("await plain value after cancel:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
