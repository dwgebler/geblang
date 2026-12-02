package bytecode_test

import "testing"

const staticConcurrencySource = `import io;
import async;
class Counter {
    static int made = 0;
    static decimal total = 0.0;
    func Counter() {
        Counter.made = Counter.made + 1;
        Counter.made += 1;
        Counter.made++;
        Counter.total = Counter.total + 1;
    }
}
class Sub extends Counter {
    func Sub() { Sub.made += 1; }
}
Counter();
Sub();
io.println("${Counter.made} ${Sub.made} ${Counter.total}");
async func build(int n): int {
    for (int i = 0; i < n; i++) {
        Counter();
        Sub();
    }
    return n;
}
list<any> tasks = [];
for (int i = 0; i < 6; i++) {
    tasks.push(build(40));
}
await async.all(tasks);
io.println(Counter.made > 7 && Counter.made <= 7 + 6 * 40 * 7);
io.println(Counter.total > 2.0);
`

func TestParityConcurrentStaticFieldWrites(t *testing.T) {
	ev, vm := parityOutputs(t, staticConcurrencySource)
	want := "7 7 2.0\ntrue\ntrue\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityConcurrentStaticFieldWritesCrossModule(t *testing.T) {
	donor := `module static_race_donor;
export class Shared {
    static int hits = 0;
}
export func bump(): void {
    Shared.hits = Shared.hits + 1;
}
`
	main := `import io;
import async;
import static_race_donor;
from static_race_donor import Shared;
async func hit(int n): int {
    for (int i = 0; i < n; i++) {
        static_race_donor.bump();
        Shared.hits += 1;
    }
    return n;
}
await hit(1);
io.println(Shared.hits);
list<any> tasks = [];
for (int i = 0; i < 6; i++) {
    tasks.push(hit(40));
}
await async.all(tasks);
io.println(Shared.hits > 2 && Shared.hits <= 2 + 6 * 40 * 2);
`
	ev, vm := parityModuleOutputs(t, map[string]string{"static_race_donor.gb": donor}, main)
	want := "2\ntrue\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
