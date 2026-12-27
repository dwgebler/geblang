package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const taskChainDonor = `module taskchaindonor;
import async;
export func later(any f): void { async.run(func(): any { return f(); }); }
export class Every {
    any f;
    func Every(any f) { this.f = f; }
    async func again(): void { if ((this.f)() as bool) { this.again(); } }
}
`

const taskChainPrelude = `import io;
import async;
import store;
import taskchaindonor as donor;
let seen = store.Store();
seen.set("n", 0);
func more(): bool { return (seen.incr("n") as int) < 500; }
`

const taskChainWait = `
while ((seen.get("n") as int) < 500) { await async.sleep(1); }
io.println(seen.get("n"));
`

func TestTaskChainsRunPastTheCallDepthLimit(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "taskchaindonor.gb"), []byte(taskChainDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, body string }{
		{"async.run", "func beat(): void { async.run(func(): void { if (more()) { beat(); } }); }\nbeat();"},
		{"async function", "async func beat(): void { if (more()) { beat(); } }\nbeat();"},
		{"sleeping async function", "async func beat(): void { await async.sleep(0); if (more()) { beat(); } }\nbeat();"},
		{"deep callback", "func deep(int n, any f): void { if (n > 0) { deep(n - 1, f); return; } f(); }\nfunc beat(): void { async.run(func(): void { deep(20, func(): void { if (more()) { beat(); } }); }); }\nbeat();"},
		{"decorated async", "func pass(any f): any { return func(): any { return f(); }; }\n@pass\nasync func beat(): void { if (more()) { beat(); } }\nbeat();"},
		{"module task", "func beat(): void { if (more()) { donor.later(beat); } }\nbeat();"},
		{"inherited async method", "class B extends donor.Every { func B() { parent(more); } }\nB().again();"},
		{"generator per step", "func steps(): generator<any> { more(); yield steps(); }\nany g = steps();\nwhile ((seen.get(\"n\") as int) < 500) { g = (g as generator<any>).next(); }"},
	}
	for _, c := range cases {
		limit := 60
		if c.name == "deep callback" {
			// Each step is over 20 deep, so on a busy machine a few starters that still run would pass 60.
			limit = 1000
		}
		ev, vm := depthLimitOutputs(t, dir, taskChainPrelude+c.body+taskChainWait, limit)
		if ev != "500\n" {
			t.Fatalf("%s: evaluator got %q", c.name, ev)
		}
		if vm != "500\n" {
			t.Fatalf("%s: vm got %q", c.name, vm)
		}
	}
}

func TestTaskWhoseSpawnerEndedHasTheWholeCallDepth(t *testing.T) {
	source := `import io;
import async;
func down(int n): int { return n == 0 ? 0 : 1 + down(n - 1); }
func spawn(int n): any {
    if (n > 0) { return spawn(n - 1); }
    let holder = [];
    holder.push(async.run(func(): int { await async.sleep(20); return down(55); }));
    return holder;
}
let holder = await async.run(func(): any { return spawn(40); });
let inner = (holder as list<any>)[0] as Task;
io.println(await inner);
`
	ev, vm := depthLimitOutputs(t, t.TempDir(), source, 60)
	if ev != "55\n" {
		t.Fatalf("evaluator got %q", ev)
	}
	if vm != "55\n" {
		t.Fatalf("vm got %q", vm)
	}
}

func TestTaskChainsKeepMemoryFlat(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "taskchaindonor.gb"), []byte(taskChainDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	prelude := `import io;
import async;
import profile;
import store;
import taskchaindonor as donor;
let seen = store.Store();
func more(): bool { return (seen.incr("n") as int) < (seen.get("target") as int); }
func heapAfter(int steps, any start): int {
    seen.set("n", 0);
    seen.set("target", steps);
    start();
    while ((seen.get("n") as int) < steps) { await async.sleep(1); }
    await async.sleep(10);
    profile.gc();
    profile.gc();
    return profile.memStats()["heapAlloc"];
}
`
	report := `
int small = heapAfter(300, beat);
int large = heapAfter(3300, beat);
io.println(large - small < 6000000 ? "flat" : "grew by ${large - small}");
`
	cases := []struct{ name, body string }{
		{"closure", "func beat(): void { async.run(func(): void { if (more()) { beat(); } }); }"},
		{"module task", "func beat(): void { if (more()) { donor.later(beat); } }"},
		{"overlapping", "func beat(): void { async.run(func(): void { if (more()) { beat(); } await async.sleep(2); }); }"},
	}
	for _, c := range cases {
		ev, vm := parityOutputsModulesDir(t, dir, prelude+c.body+report)
		if ev != "flat\n" {
			t.Fatalf("%s: evaluator %s", c.name, ev)
		}
		if vm != "flat\n" {
			t.Fatalf("%s: vm %s", c.name, vm)
		}
	}
}
