package bytecode_test

import (
	"strings"
	"testing"
)

func TestAsyncRun_FunctionsFromAnotherModule_RunAsTheTaskItReturns(t *testing.T) {
	lib := `module lib;
import async; from async.channel import Channel;
export let started = Channel(0); export let gate = Channel(1); export list<int> ran = [];
export func wrap(callable f): callable { return func(any ... a): any { return f(...a); }; }
export func awrap(callable f): callable { return async func(any ... a): any { any r = f(...a); return await r; }; }
export async func plain(int x = 1): string { WAIT }
@wrap export async func deco(int x = 1): string { WAIT }
@awrap export async func adeco(int x = 1): string { WAIT }
class K {
    async func m(int x = 1): string { WAIT }
    @awrap async func am(int x = 1): string { WAIT }
    @wrap static async func s(int x = 1): string { WAIT }
}
enum E { A; @awrap async func m(int x = 1): string { WAIT } }
export func forms(): list<any> {
    int cap = 1;
    async func nested(int x = 1): string { cap = cap; WAIT }
    async func over(int x = 1): string { cap = cap; WAIT }
    async func over(string x): string { cap = cap; return x; }
    return [plain, deco, adeco, nested, over, K().m, K().am, K.s, E.A.m];
}
export func run(any f): any { return async.run(f); }
export func call(any f): any { return f(1); }
`
	source := `import async; import io; import lib; import reflect; from lib import wrap, awrap;
@awrap async func own(int x = 1): string { OWNWAIT }
class S { @wrap static async func s(int x = 1): string { OWNWAIT } }
func check(any task): string {
    lib.started.recv();
    task.cancel();
    lib.gate.send(1);
    try { return "${typeof(await task)}"; } catch (CancelledError e) { return "stopped"; } finally { lib.gate.tryRecv(); }
}
for (f in lib.forms().concat([own, S.s, reflect.staticMethod(S, "s")])) {
    io.println("${check(async.run(f))} ${check(lib.run(f))} ${check(f(1))} ${check(lib.call(f))}");
}
await async.sleep(20);
io.println(lib.ran);
`
	wait := `started.send(1); gate.recv(); await async.sleep(1); ran.push(x); return "done";`
	source = strings.ReplaceAll(source, "OWNWAIT", strings.NewReplacer("started", "lib.started", "gate", "lib.gate", "ran.", "lib.ran.").Replace(wait))
	lib = strings.ReplaceAll(lib, "WAIT", wait)
	want := strings.Repeat("stopped stopped stopped stopped\n", 12) + "[]\n"

	ev, vm := parityModuleOutputs(t, map[string]string{"lib.gb": lib}, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestAsyncRun_DecoratedFunctionReturningATask_GivesTheTasksValue(t *testing.T) {
	lib := "module lib;\nexport func wrap(callable f): callable { return func(any ... a): any { return f(...a); }; }\nexport func awrap(callable f): callable { return async func(any ... a): any { return f(...a); }; }\n"
	source := `import async; import io; from lib import wrap, awrap;
async func seven(): int { return 7; }
@wrap async func deco(): any { return seven(); }
@awrap async func adeco(): any { return seven(); }
class K { @awrap async func m(): any { return seven(); } @wrap static async func s(): any { return seven(); } }
for (f in [deco, adeco, K().m, K.s]) { io.println("${await f()} ${await async.run(f)} ${async.call(f)}"); }
`
	want := strings.Repeat("7 7 7\n", 4)

	ev, vm := parityModuleOutputs(t, map[string]string{"lib.gb": lib}, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestTaskWrites_WhileAGeneratorWaitsAtAYield_ReachItsConsumer(t *testing.T) {
	modules := map[string]string{
		"lib.gb": `module lib;
export func relay(any g): generator<any> { for (x in g) { yield x; } }
export async func each(any g, callable f): void { for (x in g) { f(x); } }
export func wrap(callable f): callable { return func(any ... a): any { return f(...a); }; }
`,
		"steps.gb": `module steps;
import async; import io; import lib; from lib import wrap;
int seen = 0;
async func add(int n): void { seen = seen + n; }
@wrap async func deco(int n): void { seen = seen + n; }
func gen(list<any> late): generator<int> { late.push(add); await add(1); yield seen; await deco(1); yield seen; await add(1); }
async func make(): any { return gen([]); }
func note(any x): any { io.print("${x}/${seen} "); seen = seen + 10; return x; }
func finish(string name): void { io.println("${name} ${seen}"); seen = 0; }
export async func run(): void {
    for (x in gen([])) { note(x); } finish("for");
    for (x in gen([])) { note(x); await add(100); } finish("task between");
    let g = gen([]); note(g.next()); await add(100); g.close(); finish("closed");
    for (x in lib.relay(lib.relay(gen([])))) { note(x); } finish("relayed");
    await lib.each(gen([]), note); finish("another module's task");
    let moved = await make(); note(moved.next()); await async.run(func(): any { return note(moved.next()); }); finish("moved");
    let h = gen([]); let other = gen([]); note(h.next()); note(other.next()); note(h.next()); note(other.next()); finish("two");
}
`,
	}
	want := "1/1 12/12 for 23\n1/1 112/112 task between 223\n1/1 closed 111\n1/1 12/12 relayed 23\n1/1 12/12 another module's task 23\n1/1 12/12 moved 22\n1/1 12/12 23/23 34/34 two 44\n"

	ev, vm := parityModuleOutputs(t, modules, "import steps;\nawait steps.run();\n")

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestOverloads_LocalAndImportedTypesOfOneName_SelectByModule(t *testing.T) {
	modules := map[string]string{
		"alpha.gb": "module alpha;\nexport class Item {}\nexport class Sub extends Item {}\nexport enum Color { Red }\n",
		"beta.gb":  "module beta;\nexport class Item {}\n",
		"lib.gb":   "module lib;\nimport async;\nexport func pos(any f, any v): any { return f(v); }\nexport func named(any f, any v): any { return f(x: v); }\n",
	}
	source := `import async; import io; import alpha; import beta; import lib; from alpha import Item as AI;
class Item {} class Kid extends Item {} enum Color { Red }
func outer(): list<any> {
    int c = 1;
    func item(Item x): string { c = c; return "own"; }
    func item(AI x): string { c = c; return "alpha"; }
    func item(beta.Item x): string { c = c; return "beta"; }
    func color(Color x): string { c = c; return "own"; }
    func color(alpha.Color x): string { c = c; return "alpha"; }
    func listed(list<Item> x): string { c = c; return "own"; }
    func listed(list<AI> x): string { c = c; return "alpha"; }
    return [item, color, listed];
}
let f = outer();
func all(any fn, any v): void { io.print("${fn(v)} ${fn(x: v)} ${[v].map(fn)[0]} ${lib.pos(fn, v)} ${lib.named(fn, v)} ${async.call(fn, v)}; "); }
for (v in [Item(), Kid(), alpha.Item(), alpha.Sub(), beta.Item()]) { all(f[0], v); }
all(f[1], Color.Red); all(f[1], alpha.Color.Red);
all(f[2], [Item()]); all(f[2], [alpha.Item()]);
io.println("");
`
	want := ""
	for _, owner := range []string{"own", "own", "alpha", "alpha", "beta", "own", "alpha", "own", "alpha"} {
		want += strings.TrimSuffix(strings.Repeat(owner+" ", 6), " ") + "; "
	}
	want += "\n"

	ev, vm := parityModuleOutputs(t, modules, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestOverloads_GenericTypesReachedByInheritance_SelectByTypeArgument(t *testing.T) {
	lib := `module lib;
export class Box<T> { T v; func Box(T v) { this.v = v; } }
export class Text extends Box<string> { func Text() { parent("s"); } }
export interface Source<T> { func get(): T; }
export func pos(any f, any v): any { return f(v); }
`
	source := `import io; import lib;
class Box<T> { T v; func Box(T v) { this.v = v; } }
class IntBox extends Box<int> { func IntBox() { parent(1); } }
class Pair<T, U> extends Box<U> { func Pair(T a, U b) { parent(b); } }
class Own<T> extends lib.Box<T> { func Own(T v) { parent(v); } }
interface Source<T> { func get(): T; }
class Ints implements Source<int> { func get(): int { return 1; } }
class LibInts implements lib.Source<int> { func get(): int { return 1; } }
enum Kind implements Source<string> { A; func get(): string { return ""; } }
func outer(): list<any> {
    int c = 1;
    func box(Box<int> x): string { c = c; return "int"; }
    func box(Box<string> x): string { c = c; return "string"; }
    func box(lib.Box<int> x): string { c = c; return "lib int"; }
    func box(lib.Box<string> x): string { c = c; return "lib string"; }
    func source(Source<int> x): string { c = c; return "int"; }
    func source(Source<string> x): string { c = c; return "string"; }
    func source(lib.Source<int> x): string { c = c; return "lib int"; }
    func inner<T>(Box<list<T>> x): string { c = c; return "list"; }
    func inner(Box<int> x): string { c = c; return "int"; }
    return [box, source, inner];
}
let f = outer();
func show(any fn, any v): void { io.println("${fn(v)}, ${lib.pos(fn, v)}, ${[v].map(fn)[0]}"); }
for (v in [Box<int>(1), IntBox(), Pair<int, string>(1, "a"), Own<int>(1), lib.Text()]) { show(f[0], v); }
for (v in [Ints(), Kind.A, LibInts()]) { show(f[1], v); }
for (v in [Box<list<int>>([1]), IntBox()]) { show(f[2], v); }
`
	want := ""
	for _, chosen := range []string{"int", "int", "string", "lib int", "lib string", "int", "string", "lib int", "list", "int"} {
		want += chosen + ", " + chosen + ", " + chosen + "\n"
	}

	ev, vm := parityModuleOutputs(t, map[string]string{"lib.gb": lib}, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}
