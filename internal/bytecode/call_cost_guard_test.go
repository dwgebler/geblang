package bytecode_test

import (
	"fmt"
	"strings"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/runtime"
)

const costLeafModule = `module cost_leaf;
export int counter = 1;
export func add(int a, int b): int { return a + b; }
export func bump(): void { counter = counter + 1; }
export func size(list<any> xs): int { return xs.length(); }
export class P {
    int n = 0;
    func inc(int d): int { this.n = this.n + d; return this.n; }
    static func twice(int x): int { return x * 2; }
}
export class Q extends P { func P() { parent(); } }
export func gen(int n): generator<int> { for (i in 1..n) { yield i; } }
`

const costRelayModule = `module cost_relay;
export func relay(callable f, int x): any { return f(x); }
`

func TestCrossModuleOperations_ModuleNotOnTheChain_NeverWalkIt(t *testing.T) {
	modules := map[string]string{"cost_leaf.gb": costLeafModule, "cost_relay.gb": costRelayModule}
	source := `import io; import cost_leaf as leaf; import cost_relay as relay; from cost_leaf import counter;
func work(int n): string {
    let s = 0; let p = leaf.P(); let q = leaf.Q();
    for (i in 1..n) {
        s = leaf.add(s, 1); leaf.bump(); s += leaf.counter - counter;
        s += p.inc(1) - q.inc(1); s += leaf.P.twice(0); s += leaf.size([]); leaf.P(); leaf.Q();
    }
    for (v in leaf.gen(n)) { s += v - v; }
    return "${s} ${p.n} ${leaf.counter}";
}
func nest(int depth): any { return depth == 0 ? work(COUNT) : relay.relay((int x) => nest(x), depth - 1); }
io.println(nest(6));
`
	walks := func(count int) int64 {
		return bytecode.CountChainWalks(func() {
			ev, vm := parityModuleOutputs(t, modules, strings.Replace(source, "COUNT", fmt.Sprint(count), 1))
			if want := fmt.Sprintf("%d %d %d\n", count, count, count+1); ev != want || vm != want {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
			}
		})
	}

	few, many := walks(20), walks(220)

	if few != many {
		t.Fatalf("20 rounds walked the call chain %d times, 220 rounds %d times; want the same", few, many)
	}
}

func TestAsyncCall_EveryCallableKind_NeverIdentifiesTheGoroutine(t *testing.T) {
	library := `module cost_async;
export func keep(callable f): callable { return f; }
export func around(callable f): callable { return func(any ... a): any { return f(...a); }; }
export async func later(int x): int { return x; }
@around export func wrapped(int x): int { return x; }
export class Base {
    @keep func kept(int x): int { return x; }
    @around func wrapped(int x): int { return x; }
    async func later(int x): int { return x; }
    @keep static func fixed(int x): int { return x; }
}
`
	source := `import async; import io; import cost_async as lib; from cost_async import keep, around;
@keep func kept(int x): int { return x; }
@around func wrapped(int x): int { return x; }
@around async func wrappedLater(int x): int { return x; }
async func later(int x): int { return x; }
async func several(int x): int { return x; }
async func several(string x): int { return 0; }
func plain(int x): int { return x; }
class Sub extends lib.Base { @keep func own(int x): int { return x; } func __invoke(int x): int { return x; } }
let sub = Sub(); let fs = [kept, wrapped, wrappedLater, later, several, plain, lib.later, lib.wrapped, sub.kept, sub.wrapped, sub.later, sub.own, sub, lib.Base.fixed, async (int x) => x, (int x) => x];
let sum = 0;
for (i in 1..COUNT) { for (f in fs) { sum += async.call(f, 1) + async.call(f, x: 1); } }
io.println(sum == COUNT * fs.length() * 2);
`
	lookups := func(count int) int64 {
		before := runtime.GoroutineLookups()
		ev, vm := parityModuleOutputs(t, map[string]string{"cost_async.gb": library}, strings.ReplaceAll(source, "COUNT", fmt.Sprint(count)))
		if ev != "true\n" || vm != "true\n" {
			t.Fatalf("evaluator %q, vm %q, want true", ev, vm)
		}
		return runtime.GoroutineLookups() - before
	}

	few, many := lookups(3), lookups(33)

	if few != many {
		t.Fatalf("3 rounds identified the goroutine %d times, 33 rounds %d times; want the same", few, many)
	}
}
