package bytecode_test

import "testing"

const asyncInterfaceDefaultDonor = `module aidonor;
import async;
export class Base { func add(int n): int { return n + 1; } }
export interface Greeter { func greet(int n): string { return "hi ${n}"; } }
export interface Named {
    func label(): string;
    func tag(): string { return "<" + this.label() + ">"; }
}
export class DonorHello implements Greeter {}
export func viaTask(int n): string { return async.run(func(): string { return DonorHello().greet(n); }).await(); }
export func viaGenerator(): any { yield DonorHello().greet(9); }
`

func TestImportedInterfaceDefaultInTasksAndGeneratorsOnBothBackends(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"aidonor.gb": asyncInterfaceDefaultDonor}, `import io;
import async;
import aidonor;
class Hello implements aidonor.Greeter {}
class Both extends aidonor.Base implements aidonor.Greeter, aidonor.Named {
    func label(): string { return "both"; }
    async func agreet(int n): string { return this.greet(n) + this.tag(); }
    func gen(): any { yield this.greet(1); yield this.add(1); }
}
let h = Hello();
let b = Both();
io.println(async.run(func(): string { return h.greet(2); }).await());
io.println(async.run(func(): string { return b.tag(); }).await());
io.println(b.agreet(3).await());
for (any v in b.gen()) { io.println(v); }
io.println(async.run(func(): string { return async.run(func(): string { return h.greet(6); }).await(); }).await());
io.println(aidonor.viaTask(7));
for (any v in aidonor.viaGenerator()) { io.println(v); }
`)
	want := "hi 2\n<both>\nhi 3<both>\nhi 1\n2\nhi 6\nhi 7\nhi 9\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}
