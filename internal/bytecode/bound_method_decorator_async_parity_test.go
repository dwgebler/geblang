package bytecode_test

import "testing"

const boundDecoratorTaskWrappers = `class AsyncInner { any n; func AsyncInner(any n) { this.n = n; } func call(int x): any { async func inner(): int { return (this.n)(x) + 1000; } return inner(); } }
class GenInner { any n; func GenInner(any n) { this.n = n; } func call(int x): any { func inner(): any { yield 0; yield (this.n)(x); } return inner(); } }
class GenWrap { any n; func GenWrap(any n) { this.n = n; } func call(int x): any { for (v in (this.n)(x)) { yield v * 2; } } }
class AsyncWrap { any n; func AsyncWrap(any n) { this.n = n; } async func call(int x): int { return (this.n)(x) + 100; } }
`

const boundDecoratorTaskBody = `class Account {
    int base = 10;
    @asyncInner func viaAsync(int x): int { return x + this.base; }
    @genInner func viaGen(int x): int { return x + this.base; }
    @genWrap func gen(int x): any { yield x + this.base; yield x + this.base + 1; }
    @asyncWrap func viaAsyncWrap(int x): int { return x + this.base; }
}
class Savings extends Account { func Savings() { this.base = 50; } }
func collect(any g): list<any> { let out = []; for (v in g) { out.push(v); } return out; }
async func awaitElsewhere(Account a): int { return await a.viaAsync(1); }
async func iterateElsewhere(Account a): list<any> { return collect(a.viaGen(2)); }
io.println(await Account().viaAsync(1));
io.println(await Savings().viaAsync(1));
io.println(collect(Savings().viaGen(2)));
let g = Account().viaGen(2);
io.println(g.next());
io.println(g.next());
io.println(collect(Savings().gen(1)));
io.println(await Savings().viaAsyncWrap(1));
io.println(await awaitElsewhere(Savings()));
io.println(await iterateElsewhere(Savings()));
let mv = Savings().viaAsync;
io.println(await mv(3));
`

const boundDecoratorTaskWant = "1011\n1051\n[0, 52]\n0\n12\n[102, 104]\n151\n1051\n[0, 52]\n1053\n"

func TestBoundMethodDecoratorReceiverInTasksOnBothBackends(t *testing.T) {
	source := "import io;\n" + boundDecoratorTaskWrappers + `func asyncInner(any next): any { return AsyncInner(next).call; }
func genInner(any next): any { return GenInner(next).call; }
func genWrap(any next): any { return GenWrap(next).call; }
func asyncWrap(any next): any { return AsyncWrap(next).call; }
` + boundDecoratorTaskBody
	ev, vm := parityOutputs(t, source)
	if ev != vm || ev != boundDecoratorTaskWant {
		t.Fatalf("no loader: evaluator=%q\nvm=%q\nwant=%q", ev, vm, boundDecoratorTaskWant)
	}
	ev, vm = parityModuleOutputs(t, map[string]string{}, source)
	if ev != vm || ev != boundDecoratorTaskWant {
		t.Fatalf("loader: evaluator=%q\nvm=%q\nwant=%q", ev, vm, boundDecoratorTaskWant)
	}
}

func TestBoundMethodDecoratorReceiverInTasksCrossModuleOnBothBackends(t *testing.T) {
	modules := map[string]string{"bmdtaskdonor.gb": "module bmdtaskdonor;\n" + boundDecoratorTaskWrappers + `export func asyncInner(any next): any { return AsyncInner(next).call; }
export func genInner(any next): any { return GenInner(next).call; }
export func genWrap(any next): any { return GenWrap(next).call; }
export func asyncWrap(any next): any { return AsyncWrap(next).call; }
`}
	source := "import io;\nfrom bmdtaskdonor import asyncInner, genInner, genWrap, asyncWrap;\n" + boundDecoratorTaskBody
	ev, vm := parityModuleOutputs(t, modules, source)
	if ev != vm || ev != boundDecoratorTaskWant {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, boundDecoratorTaskWant)
	}
}
