package bytecode_test

import "testing"

func TestParityTasksMapRunsNoMoreWorkersThanItsLimit(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import async;
import async.tasks as tasks;
import io;
import sys;

let ids = tasks.map(range(1, 200), func(int i): int { await async.sleep(0); return sys.goroutineId(); }, {"concurrency": 3});
io.println("${ids.length()} ${ids.unique().length() <= 3}");
io.println(tasks.map([20, 1, 10], func(int ms): string { await async.sleep(ms); return "ms ${ms}"; }, {"concurrency": 2}));
try {
    tasks.map([1, 2, 3, 4], func(int i): int { if (i == 2) { throw ValueError("two"); } await async.sleep(50); return i; }, {"concurrency": 2});
} catch (ValueError e) {
    io.println(e.message);
}
`)
	want := "200 true\n[\"ms 20\", \"ms 1\", \"ms 10\"]\ntwo\n"
	if ev != want || vm != want {
		t.Fatalf("bounded tasks.map:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
