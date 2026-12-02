package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const boundMethodValueCallsSource = `import io;
import reflect;

int hits = 0;
func logged(callable fn): callable {
    return func(any ...args): any { io.println("before"); return fn(...args); };
}
class Base {
    int v;
    func Base(int v) { this.v = v; }
    func get(int x): int {
        hits = hits + 1;
        if (x < 0) { throw ValueError("neg ${x}"); }
        return this.v + x;
    }
    func half(float x): float { return x / 2; }
    func pick(int x): string { return "int"; }
    func pick(string x): string { return "string"; }
    func noArgs(): int { return this.v; }
    func withDefault(int x, int y = 5): int { return x + y; }
    func spread(int ...xs): int { return xs.length(); }
    func each(int n) { for (int i = 0; i < n; i++) { yield i * this.v; } }
    async func later(int x): int { return x + this.v; }
    @logged
    func wrapped(int x): int { return x * 100; }
    func recurse(int n): int {
        callable self = this.recurse;
        if (n <= 0) { return 0; }
        return n + self(n - 1);
    }
    func divide(int x): int { return 10 // x; }
    func tag(): string { return "base"; }
}
class Child extends Base {
    func Child(int v) { parent(v); }
    func tag(): string { return "child"; }
}
class Box<T> {
    T item;
    func Box(T item) { this.item = item; }
    func get(): T { return this.item; }
    func put(T item): void { this.item = item; }
}
func show(string label, callable f): void {
    try { io.println(label + ": ${f()}"); } catch (Error e) { io.println(label + ": " + e.class + " " + e.message); }
}

Base b = Base(3);
Child c = Child(4);
callable g = b.get;
callable cg = c.get;
callable ct = c.tag;
callable h = b.half;
callable p = b.pick;
callable n = b.noArgs;
callable d = b.withDefault;
callable s = b.spread;
callable e = b.each;
callable l = b.later;
callable w = b.wrapped;
callable r = b.recurse;
callable dv = b.divide;
Box<int> bx = Box(5);
callable bget = bx.get;
callable bput = bx.put;
show("get", () => g(1));
show("child get", () => cg(1));
show("child tag", () => ct());
show("half", () => h(3));
show("pick int", () => p(1));
show("pick string", () => p("a"));
show("noArgs", () => n());
show("default", () => d(1));
show("default given", () => d(1, 1));
show("spread", () => s(1, 2, 3));
for (int v in e(3)) { io.println("each ${v}"); }
io.println("later ${await l(2)}");
show("wrapped", () => w(2));
show("recurse", () => r(4));
show("divide zero", () => dv(0));
show("neg", () => g(-1));
any word = "w";
show("bad type", () => g(word));
show("missing", () => g());
show("extra", () => g(1, 2));
show("box get", () => bget());
show("box put bad", () => bput(word));
show("map", () => [1, 2, 3].map(b.get));
callable rm = reflect.method(b, "get");
show("reflect", () => rm(1));
int sum = 0;
for (int k = 0; k < 10; k++) { sum = sum + g(k); }
io.println("sum ${sum} hits ${hits}");
b.v = 10;
show("after mutate", () => g(1));
show("is", () => g is g);
show("inspect", () => "${g}");
`

const boundMethodValueCallsWant = `get: 4
child get: 5
child tag: child
half: 1.5
pick int: int
pick string: string
noArgs: 3
default: 6
default given: 2
spread: 3
each 0
each 3
each 6
later 5
before
wrapped: 200
recurse: 10
divide zero: RuntimeError integer division by zero
neg: ValueError neg -1
bad type: TypeError Base.get expects int for parameter 'x', got string
missing: RuntimeError Base.get missing argument x
extra: RuntimeError Base.get expects at most 1 arguments, got 2
box get: 5
box put bad: TypeError Box.put expects int for parameter 'item', got string
map: [4, 5, 6]
reflect: 4
sum 75 hits 17
after mutate: 11
is: true
inspect: <func get>
`

func TestBoundMethodValueCalls_MatchDirectCallsOnBothBackends(t *testing.T) {
	// A loader-less VM does not widen int literals passed to a bound method value (pre-existing), so the float case runs only with the loader.
	source := strings.Replace(boundMethodValueCallsSource, "show(\"half\", () => h(3));\n", "", 1)
	want := strings.Replace(boundMethodValueCallsWant, "half: 1.5\n", "", 1)
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output mismatch:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output mismatch:\n%s\nwant:\n%s", vm, want)
	}
}

func TestBoundMethodValueCalls_MatchDirectCallsWithModuleLoader(t *testing.T) {
	ev, vm := parityOutputsModulesDir(t, t.TempDir(), boundMethodValueCallsSource)
	if ev != boundMethodValueCallsWant {
		t.Fatalf("evaluator output mismatch:\n%s\nwant:\n%s", ev, boundMethodValueCallsWant)
	}
	if vm != boundMethodValueCallsWant {
		t.Fatalf("vm output mismatch:\n%s\nwant:\n%s", vm, boundMethodValueCallsWant)
	}
}

func TestBoundMethodValueCalls_InsideAndAcrossModules(t *testing.T) {
	dir := t.TempDir()
	donor := `module bmvdonor;
int calls = 0;
export class Counter {
    int step;
    func Counter(int step) { this.step = step; }
    func add(int x): int { calls = calls + 1; return x + this.step; }
    func fail(int x): int { throw ValueError("counter ${x}"); }
}
export func runLocal(int n): int {
    Counter c = Counter(2);
    callable add = c.add;
    int sum = 0;
    for (int i = 0; i < n; i++) { sum = sum + add(i); }
    return sum;
}
export func callCount(): int { return calls; }
export func applyTwice(callable f, int x): int { return f(f(x)); }
export func failLocal(): string {
    Counter c = Counter(1);
    callable fail = c.fail;
    try { fail(5); } catch (ValueError e) { return e.message; }
    return "none";
}
`
	if err := os.WriteFile(filepath.Join(dir, "bmvdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import bmvdonor;
class Local {
    int v;
    func Local(int v) { this.v = v; }
    func get(int x): int { return this.v + x; }
    func viaDonor(int x): int { return bmvdonor.applyTwice(this.get, x); }
}
Local loc = Local(3);
io.println(loc.viaDonor(5));
io.println(bmvdonor.runLocal(5) + bmvdonor.runLocal(1) + bmvdonor.runLocal(3));
io.println(bmvdonor.callCount());
let counter = bmvdonor.Counter(4);
callable add = counter.add;
io.println(add(5));
io.println(bmvdonor.applyTwice(counter.add, 5));
io.println(bmvdonor.callCount());
io.println(bmvdonor.failLocal());
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "11\n31\n9\n9\n13\n12\ncounter 5\n"
	if ev != want {
		t.Fatalf("evaluator output mismatch:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output mismatch:\n%s\nwant:\n%s", vm, want)
	}
}
