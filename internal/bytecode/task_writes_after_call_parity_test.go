package bytecode_test

import "testing"

func TestTaskWrites_AfterTheStartingCallEnded_ReachTheModule(t *testing.T) {
	module := `module mod;
import async;
int loaded = 0; int stepped = 0; int thrown = 0; int hits = 0;
let atLoad = async.run(func(): void { await async.sleep(5); loaded = 5; });
export func loading(): any { return atLoad; }
export func steps(callable keep): generator<int> {
    keep(async.run(func(): void { await async.sleep(2); stepped = stepped + 1; }));
    yield 1;
}
export func fails(callable keep): void {
    keep(async.run(func(): void { await async.sleep(2); thrown = thrown + 1; }));
    throw ValueError("x");
}
export func bump(int n): any { return async.run(func(): void { hits = hits + n; }); }
export func state(): string { return "${loaded} ${stepped} ${thrown} ${hits}"; }
`
	source := `import async; import io; import mod;
list<any> tasks = [];
func keep(any task): void { tasks.push(task); }
await mod.loading();
for (i in 0..<3) {
    for (step in mod.steps(keep)) {}
    try { mod.fails(keep); } catch (ValueError e) {}
    for (task in tasks) { await task; }
}
for (i in 0..<300) {
    for (task in [1].map(mod.bump)) { await task; }
    await mod.bump(1);
}
io.println(mod.state());
`
	want := "5 3 3 600\n"

	ev, vm := parityModuleOutputs(t, map[string]string{"mod.gb": module}, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}
