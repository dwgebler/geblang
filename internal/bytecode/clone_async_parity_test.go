package bytecode_test

import "testing"

func TestParityCloneDeepWhileTasksWriteFields(t *testing.T) {
	source := `import io;
import async;
import clone;
import freeze;

class Counter {
    int v = 0;
    func Counter() {}
}

async func copyWhileWriting(Counter shared, int n): int {
    let total = 0;
    for (i in 1..n) {
        shared.v = shared.v + 1;
        let copy = clone.deep(shared);
        let held = [shared].deepCopy();
        if (copy.v >= 1 && held[0].v >= 1 && !freeze.isFrozen(copy)) {
            total = total + 1;
        }
        await async.sleep(0);
    }
    return total;
}

let shared = Counter();
let tasks = [];
for (i in 1..4) {
    tasks.push(copyWhileWriting(shared, 40));
}
io.println(await async.all(tasks));
`
	want := "[40, 40, 40, 40]\n"
	ev, vm := parityOutputsStdlib(t, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
