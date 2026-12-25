package bytecode_test

import (
	"strings"
	"testing"
)

const overloadedLibModule = `module lib;
import async; import sys; import alpha; import beta;
export func call(any f, any ... a): any { return async.call(f, ...a); }
export func named(any f, any v): any { return async.call(f, x: v); }
export func wrap(callable f): callable { return func(any ... a): any { return f(...a); }; }
export async func pick(alpha.Item item): string { return "alpha ${sys.goroutineId()}"; }
export async func pick(beta.Item item): string { return "beta ${sys.goroutineId()}"; }
`

func TestAsyncCall_NestedAndDecoratedStaticFunctions_RunOnTheCallersTask(t *testing.T) {
	modules := map[string]string{"lib.gb": overloadedLibModule, "alpha.gb": "module alpha;\nexport class Item {}\n", "beta.gb": "module beta;\nexport class Item {}\n"}
	source := `import async; import io; import lib; import reflect; import sys; from lib import wrap;
int me = sys.goroutineId();
func here(any r): string { return r == me ? "here" : "elsewhere"; }
func all(string tag, any f): void {
    io.println("${tag} ${here(async.call(f, 1))} ${here(lib.call(f, 1))} ${here(async.call(f, x: 1))} ${here(lib.named(f, 1))}");
}
class W {
    @wrap static async func work(int x = 1): int { return sys.goroutineId(); }
    @wrap static func plain(int x = 1): any { return async.run(func(): int { return sys.goroutineId(); }); }
}
async func inner(): int { return sys.goroutineId(); }
func outer(): void {
    int cap = me;
    async func nested(int x = 1): int { cap = cap; return sys.goroutineId(); }
    func sync(int x = 1): any { cap = cap; return inner(); }
    func viaLib(int x = 1): any { cap = cap; return lib.wrap(inner)(); }
    async func several(int x): int { cap = cap; return sys.goroutineId(); }
    async func several(string x): int { cap = cap; return sys.goroutineId(); }
    all("nested", nested); all("sync", sync); all("viaLib", viaLib); all("several", several);
}
outer();
all("static", W.work); all("plain", W.plain); all("reflected", reflect.staticMethod(W, "work"));
io.println("${typeof(await async.run(W.work))} ${typeof(await async.run(W.plain))}");
`
	own, other := strings.Repeat(" here", 4), strings.Repeat(" elsewhere", 4)
	want := "nested" + own + "\nsync" + other + "\nviaLib" + other + "\nseveral" + own + "\nstatic" + own + "\nplain" + other + "\nreflected" + own + "\nint Task\n"

	ev, vm := parityModuleOutputs(t, modules, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestOverloads_SameTypeNameInTwoModules_SelectByModule(t *testing.T) {
	modules := map[string]string{"lib.gb": overloadedLibModule, "alpha.gb": "module alpha;\nexport class Item {}\n", "beta.gb": "module beta;\nexport class Item {}\n",
		"caller.gb": "module caller;\nexport func positional(any f, any v): any { return f(v); }\nexport func named(any f, any v): any { return f(item: v); }\n"}
	source := `import async; import io; import sys; import lib; import caller; import alpha as al; import beta;
func top(al.Item item): string { return "a"; }
func top(beta.Item item): string { return "b"; }
func top(list<al.Item> item): string { return "la"; }
func top(list<beta.Item> item): string { return "lb"; }
func outer(): void {
    int cap = 1;
    func nested(al.Item item): string { cap = cap; return "a"; }
    func nested(beta.Item item): string { cap = cap; return "b"; }
    func nested(list<al.Item> item): string { cap = cap; return "la"; }
    func nested(list<beta.Item> item): string { cap = cap; return "lb"; }
    for (f in [top, nested]) {
        io.println("${f(al.Item())} ${f(item: beta.Item())} ${f([al.Item()])} ${f(item: [beta.Item()])} ${[al.Item(), beta.Item()].map(f)}");
        io.println("${caller.positional(f, al.Item())} ${caller.named(f, beta.Item())} ${async.call(f, item: al.Item())} ${async.call(f, beta.Item())}");
    }
}
outer();
let f = lib.pick;
io.println("${async.call(f, item: al.Item()) == "alpha ${sys.goroutineId()}"} ${async.call(f, item: beta.Item()) == "beta ${sys.goroutineId()}"}");
`
	want := strings.Repeat("a b la lb [\"a\", \"b\"]\na b a b\n", 2) + "true true\n"

	ev, vm := parityModuleOutputs(t, modules, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}
