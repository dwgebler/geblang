package bytecode_test

import "testing"

func TestReflectedAsyncMethodIsOneTaskOnBothBackends(t *testing.T) {
	source := `import io;
import reflect;
class K {
    int base = 10;
    async func m(int x): int { return x + this.base; }
    async func m(string s): string { return s + "!"; }
    async func one(int x): int { return x * 2; }
}
class Kid extends K {}
let bound = reflect.method(Kid(), "one");
let t = bound(4);
io.println(typeof(t));
io.println(await t);
let over = reflect.method(K(), "m");
io.println(await over(1));
io.println(await over("a"));
let unbound = reflect.method(K, "one");
io.println(await unbound(Kid(), 5));
async func inTask(): int { return await bound(6); }
io.println(await inTask());
`
	want := "Task\n8\n11\na!\n10\n12\n"
	ev, vm := parityOutputs(t, source)
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
