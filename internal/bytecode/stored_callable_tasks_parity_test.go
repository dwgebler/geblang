package bytecode_test

import "testing"

const storedCallableDonor = `module scdonor;
let slot = [null];
export func stash(any f): void { slot[0] = f; }
export func boom(int x, int y = 2): int { throw ValueError("donor"); }
export func makeBoom(): any { return func(int x, int y = 2): int { return boom(x, y); }; }
export func pos(any f): any {
    return f(1);
}
export func named(any f): any {
    return f(x: 1);
}
export func deferred(any f): void {
    defer f(x: 1);
}
export async func total(any receiver): int {
    let f = slot[0];
    int n = 0;
    for (i in range(1, 10)) {
        n = n + (receiver == null ? f(x: 1) as int : f(receiver, x: 1) as int);
    }
    return n;
}
`

func TestStoredCallablesRunOnTheCallingTaskOnBothBackends(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"scdonor.gb": storedCallableDonor}, `import io;
import reflect;
import scdonor as d;
func work(int x, int y): int { int n = 0; for (i in range(1, 20)) { n = n + i; } return x * 100 + y; }
func plain(int x, int y = 7): int { return work(x, y); }
class Base { func m(int x, int y = 7): int { return work(x, y); } }
class Sub extends Base {}
enum Shade { Light, Dark; func e(int x, int y = 7): int { return work(x, y); } func o(int x, int y = 7): int { return work(x, y); } func o(string s): string { return s; } }
func nested(): any { func inner(int x, int y = 7): int { return work(x, y); } return inner; }
func check(string label, any f, any receiver = null): void {
    d.stash(f);
    let tasks = [];
    for (i in range(1, 4)) { tasks.push(d.total(receiver)); }
    int own = 0;
    for (i in range(1, 60)) { own = own + Sub().m(i); }
    int sum = 0;
    for (t in tasks) { sum = sum + ((await t) as int); }
    io.println("${label} ${sum} ${own}");
}
check("function", plain);
check("nested", nested());
check("method", Sub().m);
check("enum", Shade.Light.e);
check("enum overload", Shade.Light.o);
check("unbound", reflect.method(Sub, "m"), Sub());
check("unbound enum", reflect.method(Shade, "e"), Shade.Dark);
`)
	want := "function 4280 183420\nnested 4280 183420\nmethod 4280 183420\nenum 4280 183420\nenum overload 4280 183420\nunbound 4280 183420\nunbound enum 4280 183420\n"
	if ev != vm || vm != want {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}

func TestStoredCallableTracesKeepTheCallLineOnBothBackends(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"scdonor.gb": storedCallableDonor}, `import io;
import errors;
import scdonor as d;
func boom(int x, int y = 2): int { throw ValueError("entry"); }
func show(any e): void {
    let names = [];
    for (f in errors.frames(e)) { names.push("${f["function"]}:${f["line"]}"); }
    io.println(names.join(" < "));
}
for (f in [boom, d.boom, d.makeBoom()]) {
    try { d.pos(f); } catch (Error e) { show(e); }
    try { d.named(f); } catch (Error e) { show(e); }
    try { d.deferred(f); } catch (Error e) { show(e); }
}
`)
	want := `boom:4 < pos:7 < <top level>:11
boom:4 < named:10 < <top level>:12
boom:4 < deferred:13 < <top level>:13
boom:4 < pos:7 < <top level>:11
boom:4 < named:10 < <top level>:12
boom:4 < deferred:13 < <top level>:13
boom:4 < <closure>:5 < pos:7 < <top level>:11
boom:4 < <closure>:5 < named:10 < <top level>:12
boom:4 < <closure>:5 < deferred:13 < <top level>:13
`
	if ev != vm || vm != want {
		t.Fatalf("evaluator=%s\nvm=%s", ev, vm)
	}
}

func TestStoredMethodOfSourceBackedModuleClassKeepsItsReceiverOnBothBackends(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{}, `import async.sync as sync;
import io;
func locked(any l): void { l.lock(); defer l.unlock(); }
func later(any f): void { defer f(); }
let group = sync.WaitGroup();
group.add(2);
let done = group.done;
done();
later(done);
group.wait();
let mutex = sync.Mutex();
locked(mutex);
let unlock = mutex.unlock;
mutex.lock();
unlock();
locked(mutex);
io.println("released");
`)
	if ev != vm || vm != "released\n" {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}
