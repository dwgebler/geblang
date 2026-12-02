package bytecode_test

import "testing"

const forwardedReceiverRaceDonor = `module fwdracedonor;
class AsyncInner { any n; func AsyncInner(any n) { this.n = n; } func call(int x): any { async func inner(): int { return (this.n)(x) + 1000; } return inner(); } }
class AsyncWrap { any n; func AsyncWrap(any n) { this.n = n; } async func call(int x): int { return (this.n)(x) + 100; } }
export func asyncInner(any next): any { return AsyncInner(next).call; }
export func asyncWrap(any next): any { return AsyncWrap(next).call; }
`

const forwardedReceiverRaceBody = `class Acc {
    int id;
    func Acc(int id) { this.id = id; }
    @asyncInner func viaAsync(int x): int { return x + this.id; }
    @asyncWrap func viaWrap(int x): int { return x + this.id; }
}
class Sub extends Acc { func Sub(int id) { parent(id + 100000); } }
async func relay(Acc a): int { return await a.viaAsync(0); }
let tasks = [];
let want = [];
for (i in range(1, 200)) {
    let a = i % 2 == 0 ? Acc(i) : Sub(i);
    tasks.push(a.viaAsync(0));
    want.push(a.id + 1000);
    tasks.push(a.viaWrap(0));
    want.push(a.id + 100);
    tasks.push(relay(a));
    want.push(a.id + 1000);
    let mv = a.viaAsync;
    tasks.push(mv(1));
    want.push(a.id + 1001);
}
let bad = 0;
let k = 0;
for (t in tasks) {
    if ((await t) != want[k]) { bad = bad + 1; }
    k = k + 1;
}
io.println("tasks ${tasks.length()} mismatches ${bad}");
`

const forwardedReceiverRaceWant = "tasks 800 mismatches 0\n"

func TestForwardedReceiverConcurrentTasksCrossModuleOnBothBackends(t *testing.T) {
	modules := map[string]string{"fwdracedonor.gb": forwardedReceiverRaceDonor}
	source := "import io;\nfrom fwdracedonor import asyncInner, asyncWrap;\n" + forwardedReceiverRaceBody
	for round := 0; round < 3; round++ {
		ev, vm := parityModuleOutputs(t, modules, source)
		if ev != vm || ev != forwardedReceiverRaceWant {
			t.Fatalf("round %d: evaluator=%q\nvm=%q\nwant=%q", round, ev, vm, forwardedReceiverRaceWant)
		}
	}
}

func TestForwardedReceiverConcurrentTasksSameModuleOnBothBackends(t *testing.T) {
	source := "import io;\n" + forwardedReceiverRaceDonor[len("module fwdracedonor;\n"):] + forwardedReceiverRaceBody
	ev, vm := parityOutputs(t, source)
	if ev != vm || ev != forwardedReceiverRaceWant {
		t.Fatalf("no loader: evaluator=%q\nvm=%q\nwant=%q", ev, vm, forwardedReceiverRaceWant)
	}
	ev, vm = parityModuleOutputs(t, map[string]string{}, source)
	if ev != vm || ev != forwardedReceiverRaceWant {
		t.Fatalf("loader: evaluator=%q\nvm=%q\nwant=%q", ev, vm, forwardedReceiverRaceWant)
	}
}
