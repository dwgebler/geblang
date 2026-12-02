package bytecode_test

import (
	"strings"
	"testing"
)

const asyncModelDecorators = `func plus(any next): any { return func(int x): any { return next(x) + 1; }; }
func times(any next): any { return func(int x): any { return next(x) * 10; }; }
func five(any next): any { return func(int x): any { return 5; }; }
func same(any next): any { return next; }
func asyncPlain(any next): any { return async func(int x): any { return next(x) + 100; }; }
func asyncAwaiting(any next): any { return async func(int x): any { return (await next(x)) + 200; }; }
func generatorWrap(any next): any { return func(int x): any { yield next(x); }; }
func kind(any next): any { return func(int x): any { return typeof(next(x)); }; }
async func tripled(int x): int { return x * 3; }
func taskReturning(any next): any { return func(int x): any { return tripled(next(x)); }; }
func spread(any next): any { return func(any ...a): any { return next(...a) + 1; }; }
`

const asyncModelDecorated = `class Counter {
    int base = 10;
    @plus async func m(int x): int { return x + this.base; }
    @five async func f5(int x): int { return x; }
    @plus static async func st(int x): int { return x + 1000; }
    @generatorWrap async func g(int x): int { return x + this.base; }
    @asyncPlain async func ap(int x): int { return x + this.base; }
    @plus async func boom(int x): int { throw ValueError("bad ${x}"); }
    async func plain(int x): int { return x + this.base; }
}
class Child extends Counter { func Child() { this.base = 50; } }
@plus @times async func stacked(int x): int { return x; }
@same async func identity(int x): int { return x + 7; }
@asyncAwaiting async func awaiting(int x): int { return x; }
@taskReturning async func viaTask(int x): int { return x + 1; }
@kind async func seen(int x): int { return x; }
@plus async func top(int x): int { return x; }
@spread async func pair(int x): int { return x; }
@spread async func pair(int x, int y): int { return x + y; }
func nested(int x): any {
    @plus async func n(int y): int { return y * 2; }
    return n(x);
}
func nestedKind(int x): any {
    @kind async func n(int y): int { return y; }
    return n(x);
}
func shapes(): list<any> {
    let c = Child();
    return [typeof(top(1)), typeof(c.m(1)), typeof(c.f5(1)), typeof(Counter.st(1)), typeof(c.g(1)), typeof(identity(1)), typeof(nested(1)), typeof(c.plain(1))];
}
func values(): list<any> {
    let c = Child();
    let mv = c.m;
    let rm = reflect.method(c, "m");
    let ru = reflect.method(Counter, "m");
    let out = [await top(1), await c.m(1), await c.f5(1), await Counter.st(1), typeof(await c.g(1)), await c.ap(1), await stacked(2), await identity(1)];
    out.extend([await awaiting(1), await viaTask(1), await seen(1), await nested(3), await nestedKind(3), await mv(2), await rm(3), await ru(c, 4), await c.plain(9)]);
    Task one = pair(1);
    Task two = pair(1, 2);
    out.extend([await one, await two]);
    try { await c.boom(7); } catch (ValueError e) { out.push(e.message); }
    return out;
}
async func inTask(): list<any> { return values(); }
`

const asyncModelRun = `io.println(shapes());
io.println(values());
io.println(await inTask());
`

const asyncModelShapes = "[Task, Task, Task, Task, Task, Task, Task, Task]\n"
const asyncModelValues = `[2, 52, 5, 1002, generator, 151, 21, 8, 201, 6, int, 7, int, 53, 54, 55, 59, 2, 4, "bad 7"]` + "\n"

func TestAsyncDecoratorModelOnBothBackends(t *testing.T) {
	source := "import io;\nimport reflect;\n" + asyncModelDecorators + asyncModelDecorated + asyncModelRun
	want := asyncModelShapes + asyncModelValues + asyncModelValues
	ev, vm := parityOutputs(t, source)
	if ev != vm || ev != want {
		t.Fatalf("no loader: evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
	ev, vm = parityModuleOutputs(t, map[string]string{}, source)
	if ev != vm || ev != want {
		t.Fatalf("loader: evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}

func TestAsyncDecoratorModelFromAnotherModuleOnBothBackends(t *testing.T) {
	modules := map[string]string{"amdecorators.gb": "module amdecorators;\n" + exportDeclarations(asyncModelDecorators)}
	source := "import io;\nimport reflect;\nfrom amdecorators import plus, times, five, same, asyncPlain, asyncAwaiting, generatorWrap, kind, taskReturning, spread;\n" + asyncModelDecorated + asyncModelRun
	want := asyncModelShapes + asyncModelValues + asyncModelValues
	ev, vm := parityModuleOutputs(t, modules, source)
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}

func TestAsyncDecoratorModelOnImportedMembersOnBothBackends(t *testing.T) {
	exported := strings.NewReplacer("\n@plus async func top", "\n@plus export async func top", "\n@plus @times async func", "\n@plus @times export async func").Replace(exportDeclarations(asyncModelDecorators + asyncModelDecorated))
	modules := map[string]string{"amdecorated.gb": "module amdecorated;\nimport reflect;\n" + exported}
	source := `import io;
import amdecorated as d;
io.println(d.shapes());
io.println(d.values());
io.println(await d.inTask());
let c = d.Child();
let mv = c.m;
io.println([typeof(d.top(1)), typeof(c.f5(1)), typeof(d.nested(1))]);
io.println([await d.top(1), await c.m(1), await c.f5(1), await d.Counter.st(1), await c.ap(1), await d.stacked(2), await d.nested(3), await mv(2)]);
`
	want := asyncModelShapes + asyncModelValues + asyncModelValues + "[Task, Task, Task]\n[2, 52, 5, 1002, 151, 21, 7, 53]\n"
	ev, vm := parityModuleOutputs(t, modules, source)
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
