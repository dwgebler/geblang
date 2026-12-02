package bytecode_test

import "testing"

const throwGlobalWritesDonor = `module tgdonor;
int count = 0;
export func current(): int { return count; }
export class Base {
    func fail() { count = count + 1; throw Error("boom"); }
    func failWith(any cb) { count = count + 1; throw Error("boom"); }
    async func afail() { count = count + 1; throw Error("boom"); }
}
export func runWith(any f): void { f(); }
export func deferFail(): void {
    defer func(): void { count = count + 1; }();
    throw Error("boom");
}
`

func TestGlobalWriteBeforeThrowPersistsWithoutLeaseOnBothBackends(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"tgdonor.gb": throwGlobalWritesDonor}, `import io;
import test;
import tgdonor;
class Child extends tgdonor.Base {}
class Other { func x(): int { return 1; } }
let cb = func(): int { return 1; };
func step(any f): void {
    try { f(); } catch (Error e) { }
    io.println(tgdonor.current());
}
step(func(): void { Child().failWith(cb); });
step(func(): void { Child().failWith(cb); });
step(func(): void { tgdonor.runWith(func(): void { Child().fail(); }); });
step(func(): void { Child().afail().await(); });
step(func(): void { tgdonor.deferFail(); });
test.patch(Other, "x", (Other self) => 2);
step(func(): void { Child().fail(); });
test.restoreAll();
int local = 0;
func lfail(): void { local = local + 1; throw Error("x"); }
try { [1, 2].map(func(int v): int { lfail(); return v; }); } catch (Error e) { }
io.println(local);
`)
	want := "1\n2\n3\n4\n5\n6\n1\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}
