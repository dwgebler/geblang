package bytecode_test

import "testing"

const stepperLib = `module steplib;
export int c = 0;
func deco(callable f): callable { return func(any ... a): any { c = c + 1000; return f(...a); }; }
export func touch(): int { c = c * 2 + 1; return c; }
export class T {
    func m(): int { c = c * 2 + 1; return c; }
    func __string(): string { c = c * 2 + 1; return "T"; }
    func __invoke(): int { c = c * 2 + 1; return c; }
    static func s(): int { c = c * 2 + 1; return c; }
    @deco func d(): int { c = c * 2 + 1; return c; }
    func items(): generator<int> { c = c + 1; yield c; c = c * 2 + 1; yield c; }
}
export func step(any g): string { c = c + 100; any r = g.next(); return "${r} c=${c}"; }
export func done(any g): string { c = c + 100; any r = g.done(); return "${r} c=${c}"; }
export func drain(any g): string { c = c + 100; for (x in g) { c = c + 1000; } return "c=${c}"; }
export func run(any f): any { c = c + 100; any r = f(); return "${r} c=${c}"; }
export async func astep(any g): string { c = c + 100; any r = g.next(); return "${r} c=${c}"; }
export func viaTask(any g): string { c = c + 100; any r = await stepLater(g); return "${r} c=${c}"; }
async func stepLater(any g): any { return g.next(); }
export func gen(any f): generator<int> { c = c + 1; yield 1; f(); c = c + 1; yield 2; }
export func reset(): void { c = 0; }
`

const stepperOther = `module stepother;
import steplib;
from steplib import c;
export func gen(any f): generator<int> { yield 1; f(); yield 2; }
export func direct(): generator<int> { yield 1; steplib.touch(); yield 2; }
export func first(any f): generator<int> { f(); yield 1; }
export func reads(): generator<string> { yield "first"; yield "read ${steplib.c} ${c}"; }
export func outer(any f): generator<int> { for (x in gen(f)) { yield x; } }
export func stepFor(any g): any { return g.next(); }
export async func stepTask(any g): any { return g.next(); }
`

func TestGeneratorStep_InsideAnotherCall_UsesThatCallsModuleVariables(t *testing.T) {
	modules := map[string]string{"steplib.gb": stepperLib, "stepother.gb": stepperOther}
	source := `import io; import steplib as lib; import stepother as other;
from steplib import c;
from async.channel import Channel;
int n = 0;
func inc(): int { n = n * 2 + 1; return n; }
func gen(any f): generator<int> { yield 1; f(); yield 2; }
func first(any f): generator<int> { f(); yield 1; }
func direct(): generator<int> { yield 1; lib.touch(); yield 2; }
func reads(): generator<string> { yield "first"; yield "read ${lib.c} ${c}"; }
class Mine extends lib.T {}
class Holder { func each(any f): generator<int> { yield 1; f(); yield 2; } }
class Sub extends Holder {}
func show(string label, any g, bool started = true): void {
    if (started) { g.next(); }
    io.println("${label} ${lib.step(g)} ${lib.c}");
    lib.reset();
}
show("function value", gen(lib.touch));
show("direct call", direct());
show("method", gen(lib.T().m));
show("inherited method", gen(Mine().m));
show("static", gen(lib.T.s));
show("decorated method", gen(lib.T().d));
show("invokable", gen(lib.T()));
show("string cast", gen(func(): any { return "${lib.T()}"; }));
show("closure", gen(func(): any { return lib.touch(); }));
show("generator method", Holder().each(lib.touch));
show("inherited generator method", Sub().each(lib.touch));
show("closure generator", (func(any f): generator<int> { yield 1; f(); yield 2; })(lib.touch));
show("other module", other.gen(lib.touch));
show("other module direct", other.direct());
show("nested generator", other.outer(lib.touch));
show("first step", first(lib.touch), false);
show("other first step", other.first(lib.touch), false);
show("exported read", reads());
show("other exported read", other.reads());
show("stepped through a third module", gen(func(): any { return other.stepFor(gen(lib.touch)); }));
any g = gen(lib.touch); g.next();
io.println("done ${lib.done(g)} ${lib.c}"); lib.reset();
g = gen(lib.touch);
io.println("drain ${lib.drain(g)} ${lib.c}"); lib.reset();
g = lib.T().items();
io.println("own drain ${lib.drain(g)} ${lib.c}"); lib.reset();
g = Mine().items();
io.println("inherited own drain ${lib.drain(g)} ${lib.c}"); lib.reset();
any held = null;
io.println("made in a call ${lib.run(func(): any { held = gen(lib.touch); held.next(); return 0; })} ${lib.c}");
io.println("stepped in the next ${lib.step(held)} ${lib.c}"); lib.reset();
g = gen(lib.touch); g.next();
io.println("async stepper ${await lib.astep(g)} ${lib.c}"); lib.reset();
g = gen(lib.touch); g.next();
io.println("task stepper ${lib.viaTask(g)} ${lib.c}"); lib.reset();
g = gen(lib.touch); g.next();
io.println("other task stepper ${lib.run(func(): any { return await other.stepTask(g); })} ${lib.c}"); lib.reset();
func cb(): any { n = n + 100; any r = g.next(); return "${r} n=${n}"; }
n = 0; g = lib.gen(inc); g.next();
io.println("entry function from a module generator ${lib.run(cb)} ${n}"); lib.reset();
n = 0; g = other.gen(inc); g.next();
io.println("entry function from another module generator ${lib.run(cb)} ${n}"); lib.reset();
n = 0; g = gen(inc); g.next();
io.println("entry generator inside a module call ${lib.run(cb)} ${n}"); lib.reset();
Channel<any> handed = Channel<any>(1);
async func waiter(): any { any got = handed.recv(); return got.next(); }
any early = waiter();
io.println("task older than the generator ${lib.run(func(): any { any made = gen(lib.touch); made.next(); handed.send(made); return await early; })} ${lib.c}"); lib.reset();
`
	want := `function value 2 c=201 201
direct call 2 c=201 201
method 2 c=201 201
inherited method 2 c=201 201
static 2 c=201 201
decorated method 2 c=2201 2201
invokable 2 c=201 201
string cast 2 c=201 201
closure 2 c=201 201
generator method 2 c=201 201
inherited generator method 2 c=201 201
closure generator 2 c=201 201
other module 2 c=201 201
other module direct 2 c=201 201
nested generator 2 c=201 201
first step 1 c=201 201
other first step 1 c=201 201
exported read read 100 100 c=100 100
other exported read read 100 100 c=100 100
stepped through a third module 2 c=100 100
done false c=201 201
drain c=3201 3201
own drain c=3203 3203
inherited own drain c=3203 3203
made in a call 0 c=100 100
stepped in the next 2 c=401 401
async stepper 2 c=201 201
task stepper 2 c=201 201
other task stepper 2 c=201 201
entry function from a module generator 2 n=201 c=102 201
entry function from another module generator 2 n=201 c=100 201
entry generator inside a module call 2 n=201 c=100 201
task older than the generator 2 c=201 201
`

	ev, vm := parityModuleOutputs(t, modules, source)

	if ev != want {
		t.Fatalf("evaluator:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want)
	}
}

const closerLib = `module closelib;
import collections;
export int c = 0;
export func genf(): generator<int> { try { yield 1; c = c + 10; yield 2; } finally { c = c * 2 + 1; } }
export func gend(): generator<int> { defer fin(); yield 1; yield 2; }
func fin(): void { c = c * 2 + 1; }
export class K {
    func items(): generator<int> { try { yield 1; yield 2; } finally { c = c * 2 + 1; } }
}
export func closeIt(any g): string { c = c + 100; g.close(); return "c=${c}"; }
export func first(any g): string { c = c + 100; for (x in g) { break; } return "c=${c}"; }
export func early(any g): string { c = c + 100; for (x in g) { return "early c=${c}"; } return "never"; }
export func thrown(any g): string { c = c + 100; try { for (x in g) { throw RuntimeError("out"); } } catch (Error e) { return "caught c=${c}"; } return "never"; }
export func taken(any g): string { c = c + 100; for (x in collections.take(g, 1)) { c = c + 1000; } return "c=${c}"; }
export func mapped(any g): string { c = c + 100; for (x in collections.lazyMap(g, func(int v): int { return v; })) { break; } return "c=${c}"; }
export func run(any f): any { c = c + 100; any r = f(); return "${r} c=${c}"; }
export async func aclose(any g): string { c = c + 100; g.close(); return "c=${c}"; }
export func reset(): void { c = 0; }
`

func TestGeneratorClose_InsideAnotherCall_RunsCleanupOnThatCallsModuleVariables(t *testing.T) {
	modules := map[string]string{"closelib.gb": closerLib}
	source := `import io; import closelib as lib;
int n = 0;
func mine(): generator<int> { try { yield 1; n = n + 10; yield 2; } finally { n = n * 2 + 1; } }
func deferred(): generator<int> { defer func(): void { n = n * 2 + 1; }(); yield 1; yield 2; }
func closeMine(any g): string { n = n + 100; g.close(); return "n=${n}"; }
func firstMine(any g): string { n = n + 100; for (x in g) { break; } return "n=${n}"; }
class Sub extends lib.K {}
class B { any g; func B(any g) { this.g = g; } func __string(): string { return closeMine(this.g); } func __invoke(): string { return closeMine(this.g); } static func s(any g): string { return closeMine(g); } }
func started(any g): any { g.next(); return g; }
io.println("close ${lib.closeIt(started(lib.genf()))} ${lib.c}"); lib.reset();
io.println("break ${lib.first(lib.genf())} ${lib.c}"); lib.reset();
io.println("return ${lib.early(lib.genf())} ${lib.c}"); lib.reset();
io.println("throw ${lib.thrown(lib.genf())} ${lib.c}"); lib.reset();
io.println("defer ${lib.closeIt(started(lib.gend()))} ${lib.c}"); lib.reset();
io.println("method ${lib.closeIt(started(lib.K().items()))} ${lib.c}"); lib.reset();
io.println("inherited method ${lib.closeIt(started(Sub().items()))} ${lib.c}"); lib.reset();
io.println("take ${lib.taken(lib.genf())} ${lib.c}"); lib.reset();
io.println("lazy map ${lib.mapped(lib.genf())} ${lib.c}"); lib.reset();
any g = started(lib.genf());
io.println("closure ${lib.run(func(): any { g.close(); return 0; })} ${lib.c}"); lib.reset();
io.println("task ${await lib.aclose(started(lib.genf()))} ${lib.c}"); lib.reset();
io.println("entry close ${closeMine(started(mine()))} ${n}"); n = 0;
g = started(mine());
io.println("entry close in a module call ${lib.run(func(): any { return closeMine(g); })} ${n}"); n = 0; lib.reset();
g = mine();
io.println("entry break in a module call ${lib.run(func(): any { return firstMine(g); })} ${n}"); n = 0; lib.reset();
g = started(mine());
io.println("entry close in map ${[1].map(func(int x): string { return closeMine(g); })} ${n}"); n = 0;
io.println("entry close in string cast ${B(started(mine()))} ${n}"); n = 0;
io.println("entry close in invoke ${B(started(mine()))()} ${n}"); n = 0;
io.println("entry close in static ${[started(mine())].map(B.s)} ${n}"); n = 0;
io.println("entry defer close in map ${[1].map(func(int x): string { return closeMine(started(deferred())); })} ${n}"); n = 0;
`
	want := `close c=201 201
break c=201 201
return early c=100 201
throw caught c=201 201
defer c=201 201
method c=201 201
inherited method c=201 201
take c=2201 2201
lazy map c=201 201
closure 0 c=201 201
task c=201 201
entry close n=201 201
entry close in a module call n=201 c=100 201
entry break in a module call n=201 c=100 201
entry close in map ["n=201"] 201
entry close in string cast n=201 201
entry close in invoke n=201 201
entry close in static ["n=201"] 201
entry defer close in map ["n=201"] 201
`

	ev, vm := parityModuleOutputs(t, modules, source)

	if ev != want {
		t.Fatalf("evaluator:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want)
	}
}

const lazyStageLib = `module lazylib;
import collections; import seq; import streams;
export int c = 0;
func deco(callable f): callable { return func(any ... a): any { c = c + 1000; return f(...a); }; }
func bump(any x): any { c = c * 2 + 1; return c; }
@deco func dbump(any x): any { c = c * 2 + 1; return c; }
func gbump(): generator<any> { c = c * 2 + 1; yield c; c = c * 2 + 1; yield c; }
func fails(any x): any { throw ValueError("no ${x}"); }
export class K {
    func m(any x): any { c = c * 2 + 1; return c; }
    static func s(any x): any { c = c * 2 + 1; return c; }
    func __invoke(any x): any { c = c * 2 + 1; return c; }
    func lazy(): any { c = c + 100; return collections.lazyMap([1, 2], this.m); }
}
export func get(string what): any {
    c = c + 100;
    K k = K();
    return match (what) {
        case "function" => collections.lazyMap([1, 2], bump);
        case "closure" => collections.lazyMap([1, 2], func(any x): any { c = c * 2 + 1; return c; });
        case "method" => collections.lazyMap([1, 2], k.m);
        case "static" => collections.lazyMap([1, 2], K.s);
        case "decorated" => collections.lazyMap([1, 2], dbump);
        case "invokable" => collections.lazyMap([1, 2], k);
        case "filter" => collections.lazyFilter([1, 2], func(any x): bool { c = c * 2 + 1; return true; });
        case "take of map" => collections.take(collections.lazyMap([1, 2, 3], bump), 2);
        case "map of generator" => collections.lazyMap(gbump(), func(any x): any { return x; });
        case "filter of generator" => collections.lazyFilter(gbump(), func(any x): bool { return true; });
        case "take of generator" => collections.take(gbump(), 2);
        case "stream" => streams.Stream([1, 2]).map(bump);
        case "stream filter" => streams.Stream([1, 2, 3]).filter(func(any x): bool { c = c * 2 + 1; return true; }).take(2);
        case "seq" => seq.stream([1, 2]).map(bump);
        case "failing" => collections.lazyMap([1, 2], fails);
        default => null;
    };
}
export func drain(any s): string { c = c + 100; list<any> out = []; for (x in s) { out.push(x); out.push(c); } return "${out} ${c}"; }
export func cur(): int { return c; }
export func reset(): void { c = 0; }
`

func TestLazyStage_SteppedOutsideItsModule_RunsItsFunctionOnLiveModuleVariables(t *testing.T) {
	modules := map[string]string{"lazylib.gb": lazyStageLib}
	source := `import io; import collections; import lazylib as lib;
int n = 0;
class Sub extends lib.K {}
func drainHere(any s): string { list<any> out = []; for (x in s) { out.push(x); out.push(lib.cur()); } return "${out}"; }
for (what in ["function", "closure", "method", "static", "decorated", "invokable", "filter", "take of map", "map of generator", "filter of generator", "take of generator", "stream", "stream filter"]) {
    io.println("${what}: ${drainHere(lib.get(what))} ${lib.c}"); lib.reset();
    io.println("${what} in a module call: ${lib.drain(lib.get(what))} ${lib.c}"); lib.reset();
}
io.println("method made: ${drainHere(lib.K().lazy())} ${lib.c}"); lib.reset();
io.println("inherited method made: ${drainHere(Sub().lazy())} ${lib.c}"); lib.reset();
io.println("seq: ${lib.get("seq").toList()} ${lib.c}"); lib.reset();
any g = lib.get("function");
io.println("next: ${g.next()} ${lib.cur()} ${g.next()} ${lib.cur()} ${g.done()} ${lib.c}"); lib.reset();
try { for (x in lib.get("failing")) { io.println(x); } } catch (ValueError e) { io.println("caught ${e.message}"); }
lib.reset();
g = collections.lazyMap([1, 2], func(int x): int { n = n * 2 + 1; return n; });
func drainMine(): string { n = n + 100; for (x in g) { n = n + 1000; } return "n=${n}"; }
class Box { func __string(): string { return drainMine(); } }
io.println("entry stage in a string cast: ${Box()} ${n}");
`
	want := `function: [201, 201, 403, 403] 403
function in a module call: [401, 401, 803, 803] 803 803
closure: [201, 201, 403, 403] 403
closure in a module call: [401, 401, 803, 803] 803 803
method: [201, 201, 403, 403] 403
method in a module call: [401, 401, 803, 803] 803 803
static: [201, 201, 403, 403] 403
static in a module call: [401, 401, 803, 803] 803 803
decorated: [2201, 2201, 6403, 6403] 6403
decorated in a module call: [2401, 2401, 6803, 6803] 6803 6803
invokable: [201, 201, 403, 403] 403
invokable in a module call: [401, 401, 803, 803] 803 803
filter: [1, 201, 2, 403] 403
filter in a module call: [1, 401, 2, 803] 803 803
take of map: [201, 201, 403, 403] 403
take of map in a module call: [401, 401, 803, 803] 803 803
map of generator: [201, 201, 403, 403] 403
map of generator in a module call: [401, 401, 803, 803] 803 803
filter of generator: [201, 201, 403, 403] 403
filter of generator in a module call: [401, 401, 803, 803] 803 803
take of generator: [201, 201, 403, 403] 403
take of generator in a module call: [401, 401, 803, 803] 803 803
stream: [201, 201, 403, 403] 403
stream in a module call: [401, 401, 803, 803] 803 803
stream filter: [1, 201, 2, 403] 403
stream filter in a module call: [1, 401, 2, 803] 803 803
method made: [201, 201, 403, 403] 403
inherited method made: [201, 201, 403, 403] 403
seq: [201, 403] 403
next: 201 201 403 403 true 403
caught no 1
entry stage in a string cast: n=3403 3403
`

	ev, vm := parityModuleOutputs(t, modules, source)

	if ev != want {
		t.Fatalf("evaluator:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want)
	}
}

func TestGeneratorClose_DuringItsOwnStep_EndsThatStepWithItsCleanup(t *testing.T) {
	source := `import io;
dict<string, any> box = {};
int n = 0;
func yielding(): generator<int> { try { yield 1; box["g"].close(); yield 2; } finally { n = n + 1; } }
func failing(): generator<int> { try { yield 1; box["g"].close(); yield 2; } finally { n = n + 1; throw ValueError("cleanup ${n}"); } }
func throwing(): generator<int> { yield 1; box["g"].close(); throw ValueError("body"); }
func second(any g): string { box["g"] = g; g.next(); try { any r = g.next(); return "${r} ${n}"; } catch (ValueError e) { return e.message; } }
for (i in 0..20) {
    n = 0;
    string line = "${second(yielding())}, ${second(failing())}, ${second(throwing())}";
    if (line != "null 1, cleanup 2, body") { io.println("${i}: ${line}"); }
}
int seen = 0;
box["g"] = failing();
try { for (x in box["g"]) { seen = seen + 1; } } catch (ValueError e) { io.println("loop ${seen} ${e.message}"); }
`
	want := "loop 1 cleanup 3\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want)
	}
}

func TestGeneratorAbandoned_WhileLoopingOverAnother_RunsNoProgramCode(t *testing.T) {
	source := `import io; import profile;
func inner(): generator<int> { try { yield 1; yield 2; } finally { io.println("inner cleanup"); } }
func loops(): generator<int> { for (x in inner()) { yield x; } }
func twice(): generator<int> { for (x in loops()) { yield x; } }
func start(any g): void { g.next(); }
for (i in 0..20) { start(loops()); start(twice()); }
for (i in 0..6) { profile.gc(); }
io.println("end");
`
	want := "end\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want)
	}
}

func TestLazyStage_SteppedByAnotherTask_RunsBesideItsCreator(t *testing.T) {
	source := `import io; import async; import collections;
func twice(int x): int { int r = 0; for (i in 0..200) { r = x * 2; } return r; }
async func drain(any s): int { int total = 0; for (x in s) { total = total + x; await async.sleep(0); } return total; }
func busy(): int { int k = 0; for (i in 0..3000) { k = k + twice(1); } return k; }
any mapped = drain(collections.lazyMap([1, 2, 3, 4], twice));
any kept = drain(collections.lazyFilter([1, 2, 3, 4], func(int x): bool { return twice(x) > 4; }));
any taken = drain(collections.take(collections.lazyMap([1, 2, 3, 4], twice), 2));
int mine = busy();
io.println("${await mapped} ${await kept} ${await taken} ${mine}");
`
	want := "20 7 6 6002\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want)
	}
}
