package bytecode_test

import (
	"strings"
	"testing"
)

const asyncCallModule = `module lib;
import async; import async.channel as channel; import sys;
export async func helper(channel.Channel c): int { c.recv(); return sys.goroutineId(); }
/* A helper task run on the caller's goroutine would wait here for ever. */
export async func body(string tag, int n = 1, int m = 2): string {
    int me = sys.goroutineId();
    let c = channel.Channel(0);
    let t = helper(c);
    c.send(1);
    return "${tag} ${n} ${m} ${me} ${(await t) != me}";
}
export func check(any out, int me): string {
    let parts = (out as string).split(" ");
    return "${parts[0]} ${parts[1]} ${parts[2]} here=${parts[3] == (me as string)} apart=${parts[4]}";
}
export func call(any f, int me, any ... rest): string { return check(async.call(f, ...rest), me); }
export func plain(string tag, int n = 1, int m = 2): any {
    int me = sys.goroutineId();
    let c = channel.Channel(0);
    let t = helper(c);
    c.send(1);
    return "${tag} ${n} ${m} ${me} ${(await t) != me}";
}
export func wrap(callable f): callable { return func(any ... a): any { return f(...a); }; }
export class Base {
    async func m(string tag, int n = 1, int m = 2): string { return await async.call(body, tag, n, m); }
    static async func s(string tag, int n = 1, int m = 2): string { return await async.call(body, tag, n, m); }
    @wrap async func d(string tag, int n = 1, int m = 2): string { return await async.call(body, tag, n, m); }
    async func o(string tag, int n = 1, int m = 2): string { return await async.call(body, tag, n, m); }
    func o(int x): string { return plain("sync${x}") as string; }
}
export async func over(string tag, int n = 1, int m = 2): string { return await async.call(body, tag, n, m); }
export func over(int x): string { return plain("oversync${x}") as string; }
`

func TestAsyncCall_EveryFunctionForm_RunsOnTheCallersTask(t *testing.T) {
	source := `import async; import io; import lib; from lib import wrap; import reflect; import sys;
class Sub extends lib.Base {
    async func own(string tag, int n = 1, int m = 2): string { return await async.call(lib.body, tag, n, m); }
}
async func local(string tag, int n = 1, int m = 2): string { return await async.call(lib.body, tag, n, m); }
@wrap async func deco(string tag, int n = 1, int m = 2): string { return await async.call(lib.body, tag, n, m); }
int k = 1;
let clos = async func(string tag, int n = 1, int m = 2): string { return await async.call(lib.body, tag, n * k, m); };
let s = Sub();
int me = sys.goroutineId();
let forms = [
    lib.body, local, deco, clos, s.own, s.m, lib.Base.s, s.d, s.o, lib.over, lib.plain,
    reflect.method(s, "m"), reflect.method(s, "own"), reflect.method(s, "o"), reflect.function(local),
];
for (f in forms) {
    io.println(lib.check(async.call(f, "x"), me));
    io.println(lib.call(f, me, "x"));
    io.println(lib.check(async.call(f, m: 9, tag: "x"), me));
    dict<string, any> named = {"tag": "x", "m": 9};
    io.println(lib.check(async.call(f, ...named), me));
}
io.println(lib.check(async.call(s.o, 5), me));
io.println(lib.check(async.call(lib.over, 5), me));
`
	want := strings.Repeat(strings.Repeat("x 1 2 here=true apart=true\n", 2)+strings.Repeat("x 1 9 here=true apart=true\n", 2), 15) +
		"sync5 1 2 here=true apart=true\noversync5 1 2 here=true apart=true\n"

	ev, vm := parityModuleOutputs(t, map[string]string{"lib.gb": asyncCallModule}, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestAsyncCall_FailuresAndReturnedTasks_ReachTheCaller(t *testing.T) {
	source := `import async; import async.channel as channel; import io;
async func boom(): void { throw ValueError("boom"); }
try { async.call(boom); } catch (ValueError e) { io.println("caught ${e.message}"); }
io.println(async.call(func(): any { return async.run(func(): any { return 7; }); }));
for (bad in [1, "x", null]) {
    try { async.call(bad as any); } catch (Error e) { io.println(e.message); }
}
let held = async.call;
io.println(held(func(int a): any { return a; }, 3));
let own = channel.Channel(1);
list<any> kept = [];
let task = async.run(func(): any {
    async.cancel(own.recv());
    async func work(): string { return "kept"; }
    kept.push(async.call(work));
    return null;
});
own.send(task);
for (i in 0..<1000) { if (!kept.isEmpty()) { break; } await async.sleep(5); }
io.println(kept);
`
	want := "caught boom\n7\nasync.call expects a function, got int\nasync.call expects a function, got string\nasync.call expects a function, got null\n3\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if !strings.HasPrefix(ev, want) || !strings.Contains(ev, "[\"kept\"]\n") {
		t.Fatalf("evaluator: got %q, want it to start with %q and keep the finished call", ev, want)
	}
	if ev != vm {
		t.Fatalf("evaluator %q differs from vm %q", ev, vm)
	}
}

func TestReflectedMethod_NamedArgumentsSkippingADefault_UseTheDefault(t *testing.T) {
	source := `import io; import reflect;
class A { func own(string tag, int n = 1, int m = 2): string { return "${tag} ${n} ${m}"; } }
class B extends A {}
io.println(reflect.method(A(), "own")(tag: "x", m: 9));
io.println(reflect.method(B(), "own")(tag: "y", m: 8));
`
	want := "x 1 9\ny 1 8\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestAsyncCall_NamedArguments_SelectTheFormByType(t *testing.T) {
	source := `import async; import io; import reflect; import sys;
int me = sys.goroutineId();
func here(string form): string { return "${form} ${sys.goroutineId() == me}"; }
async func work(string tag): string { return here("async"); }
func work(int tag): string { return here("sync"); }
async func wide(int n, int b = 4, int c = 5): string { return here("int ${b} ${c}"); }
func wide(decimal n, int b = 4, int c = 5): string { return here("decimal ${b} ${c}"); }
class Base {
    async func m(string tag): string { return here("async m"); }
    func m(int tag): string { return here("sync m"); }
    static async func s(string tag): string { return here("async s"); }
    static func s(int tag): string { return here("sync s"); }
}
class Sub extends Base {}
for (f in [work, Sub().m, Base.s, reflect.method(Sub(), "m")]) {
    io.println(async.call(f, tag: "x"));
    io.println(async.call(f, tag: 1));
}
io.println(async.call(wide, n: 1, c: 9));
io.println(async.call(wide, n: 1.5));
`
	want := "async true\nsync true\nasync m true\nsync m true\nasync s true\nsync s true\nasync m true\nsync m true\n" +
		"int 4 9 true\ndecimal 4 5 true\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestNestedOverloads_NamedIntArgument_PrefersTheIntForm(t *testing.T) {
	source := `import io;
func outer(): void {
    func pick(int n): string { return "int"; }
    func pick(decimal n): string { return "decimal"; }
    let f = pick;
    io.println("${pick(n: 1)} ${f(n: 1)} ${f(n: 1.5)}");
}
outer();
`
	want := "int int decimal\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

const asyncDispatchModule = `module lib;
import async; import sys;
export int me = sys.goroutineId();
export func here(string form): string { return "${form} ${sys.goroutineId() == me}"; }
export async func other(): string { return here("other"); }
export func pass(callable f): callable { return func(any ... a): any { return f(...a); }; }
export func logged(callable f): callable { return func(any ... a): any { let first = other(); return [first, f(...a)]; }; }
export class Far {
    func m(any tag): any { return here("far sync"); }
    async func p(any tag): any { return here("far async"); }
}
`

func TestAsyncCall_InheritedForms_RunTheOneDispatchPicks(t *testing.T) {
	source := `import async; import io; import lib; from lib import here, logged, other, pass; import reflect;
class Base {
    func m(any tag): any { return here("base sync"); }
    async func q(any tag): any { return here("base async"); }
    static func s(any tag): any { return here("base static"); }
}
class Sub extends Base {
    async func m(string tag): any { return here("sub async"); }
    func q(string tag): any { return [here("sub sync"), other()]; }
    static async func s(string tag): any { return here("sub static"); }
}
class Near extends lib.Far {
    async func m(string tag): any { return here("near async"); }
    func p(string tag): any { return [here("near sync"), other()]; }
}
@logged async func deco(string tag): any { return here("decorated"); }
@pass func plain(string tag): any { return [here("plain"), other()]; }
func show(any result): void {
    if (result instanceof list) { for (item in result as list<any>) { io.println(await item); } } else { io.println(result); }
}
for (f in [Sub().m, Sub.s, reflect.method(Sub(), "m"), Near().m, Sub().q, Near().p, deco, plain]) {
    show(async.call(f, "x"));
    show(async.call(f, tag: "x"));
}
for (f in [Sub().m, Sub.s, Near().m, Sub().q, Near().p]) {
    show(async.call(f, 1));
    show(async.call(f, tag: 1));
}
`
	twice := func(text string) string { return text + text }
	want := twice("sub async true\n") + twice("sub static true\n") + twice("sub async true\n") + twice("near async true\n") +
		twice("sub sync true\nother false\n") + twice("near sync true\nother false\n") + twice("other false\ndecorated true\n") + twice("plain true\nother false\n") +
		twice("base sync true\n") + twice("base static true\n") + twice("far sync true\n") + twice("base async true\n") + twice("far async true\n")

	ev, vm := parityModuleOutputs(t, map[string]string{"lib.gb": asyncDispatchModule}, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestAsyncRun_InheritedForms_RunTheOneDispatchPicks(t *testing.T) {
	source := `import async; import io;
async func other(): string { return "other"; }
class Base {
    func r(any t = 1): any { return "base sync"; }
    async func w(any t = 1): any { return "base async"; }
}
class Sub extends Base {
    async func r(string t = "x"): any { return "sub async"; }
    func w(string t = "x"): any { return other(); }
}
io.println(await async.run(Sub().r));
let inner = await async.run(Sub().w);
io.println("${typeof(inner) == "string"} ${await inner}");
`
	want := "sub async\nfalse other\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}

func TestNamedArgument_EqualToAnotherFormsDefault_StillSelectsByType(t *testing.T) {
	source := `import async; import io; import reflect;
func pick(int n, string d = "x"): string { return "int"; }
func pick(decimal n = 1.0): string { return "decimal"; }
class Picker {
    func pick(int n, string d = "x"): string { return "int"; }
    func pick(decimal n = 1.0): string { return "decimal"; }
    static func fixed(int n, string d = "x"): string { return "int"; }
    static func fixed(decimal n = 1.0): string { return "decimal"; }
}
func whole(int n = 1): int { return n; }
let p = Picker();
for (f in [pick, p.pick, Picker.fixed, reflect.method(p, "pick")]) {
    io.println("${f(n: 1)} ${f(n: 1.0)} ${async.call(f, n: 1)} ${async.call(f, n: 1.0)}");
}
io.println("${pick(n: 1)} ${p.pick(n: 1)} ${Picker.fixed(n: 1)}");
let w = whole;
try { io.println(w(n: 1.0)); } catch (Error e) { io.println("refused"); }
`
	want := "int decimal int decimal\nint decimal int decimal\nint decimal int decimal\nint decimal int decimal\nint int int\nrefused\n"

	ev, vm := parityModuleOutputs(t, nil, source)

	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}
