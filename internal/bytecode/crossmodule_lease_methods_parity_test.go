package bytecode_test

import (
	"testing"

	"geblang/internal/bytecode"
)

const leaseMethodDonor = `module lease_mdonor;
import io;

int writes = 0;
string trail = "";

export func doubled(any f): any { return func(int v): int { return (f(v) as int) * 2; }; }

export class Counter {
    int v;
    static int made = 0;

    func Counter(int v) {
        this.v = v;
        Counter.made = Counter.made + 1;
    }

    func get(): int { return this.v; }
    func add(int x): int { return this.v + x; }
    func six(int a, int b, int c, int d, int e, int f): int { return this.v + a + b + c + d + e + f; }
    func twice(float x): float { return x + x; }
    func plus(decimal d): decimal { return d + 0.5; }
    func scaled(int a, int factor = 10): int { return a * factor; }
    func summed(int... xs): int {
        int s = this.v;
        for (x in xs) {
            s = s + x;
        }
        return s;
    }
    func ident<T>(T v): T { return v; }
    func pick(int x): string { return "int"; }
    func pick(string x): string { return "string"; }
    async func later(int x): int { return this.v * x; }
    func counting(int n): any {
        for (int i = 0; i < n; i++) {
            yield i;
        }
    }
    func bump(): int {
        writes = writes + 1;
        this.v = this.v + 1;
        return writes;
    }
    func failAfterWrite(int x): int {
        writes = writes + x;
        throw ValueError("fail ${x}");
    }
    func deferred(bool fail): int {
        defer func() { trail = trail + "d"; }();
        trail = trail + "b";
        if (fail) {
            throw ValueError("deferred");
        }
        return 1;
    }
    func depth(int n): int {
        if (n == 0) {
            return 0;
        }
        return 1 + this.depth(n - 1);
    }
    func call(any f): int { return f(this.v) as int; }
    func makeRes(string name): string {
        let r = Res(name);
        return r.name;
    }
    func madeCount(): int { return Counter.made; }
}

export class Derived extends Counter {
    func Derived(int v) { parent(v); }
    func own(): int { return this.v * 10; }
}

export class Res {
    string name;
    func Res(string name) { this.name = name; }
    func ~Res() { io.println("~" + this.name); }
}

export class Box<T> {
    T item;
    func Box(T item) { this.item = item; }
    func get(): T { return this.item; }
}

export class Wrapped {
    @doubled
    func inc(int v): int { return v + 1; }
}

export func writesSoFar(): int { return writes; }
export func trailText(): string { return trail; }
`

func TestParityLeasedImportedMethods(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"lease_mdonor.gb": leaseMethodDonor})
	live, taken := bytecode.ModuleLeases("lease_mdonor")
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import lease_mdonor as donor;

let c = donor.Counter(3);
int total = 0;
for (int i = 0; i < 20; i++) {
    total = total + c.add(i) + c.get();
}
io.println(total);
io.println(c.six(1, 2, 3, 4, 5, 6));
io.println("${c.twice(3)} ${typeof(c.twice(3))}");
io.println("${c.plus(2)} ${typeof(c.plus(2))}");
io.println("${c.scaled(3)} ${c.scaled(3, 2)}");
io.println("${c.summed()} ${c.summed(1, 2, 3)}");
io.println("${c.ident("x")} ${c.ident(4)}");
io.println("${c.pick(1)} ${c.pick("a")}");
io.println(await c.later(4));
int seen = 0;
for (v in c.counting(4)) {
    seen = seen + v;
}
io.println(seen);
io.println(c.depth(300));
for (int i = 0; i < 2; i++) {
    try {
        c.add("x" as any);
    } catch (Error e) {
        io.println(e.message);
    }
}
for (int i = 0; i < 5; i++) {
    c.bump();
}
io.println("${donor.writesSoFar()} ${c.get()}");
try {
    c.failAfterWrite(10);
} catch (ValueError e) {
    io.println(e.message);
}
io.println(donor.writesSoFar());
io.println(c.bump());
io.println(c.deferred(false));
try {
    c.deferred(true);
} catch (ValueError e) {
    io.println(e.message);
}
io.println(c.deferred(false));
io.println(donor.trailText());
io.println(c.call(func(int v): int { return c.add(v) + c.bump(); }));
io.println(c.call(func(int v): int { return v * 2; }));
let d = donor.Derived(2);
io.println("${d.add(1)} ${d.own()} ${d.get()}");
let b = donor.Box<string>("boxed");
io.println(b.get());
io.println(donor.Wrapped().inc(4));
io.println(c.madeCount());
io.println(c.makeRes("a"));
io.println(c.makeRes("b"));
total = 0;
total += c.add(1);
total -= c.get();
io.println(total);
io.println([1, 2, 3].map(func(int v): int { return c.add(v); }));
`)
	want := "310\n24\n6 float\n2.5 decimal\n30 6\n3 9\nx 4\nint string\n12\n6\n300\n" +
		"Counter.add expects int for parameter 'x', got string\nCounter.add expects int for parameter 'x', got string\n" +
		"5 8\nfail 10\n15\n16\n1\ndeferred\n1\nbdbdbd\n35\n20\n3 20 2\nboxed\n10\n2\na\nb\n1\n[11, 12, 13]\n~b\n~a\n"
	if ev != want || vm != ev {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
	if got, _ := bytecode.ModuleLeases("lease_mdonor"); got != live {
		t.Fatalf("live leased workers %d after the run, want %d", got, live)
	}
	if _, total := bytecode.ModuleLeases("lease_mdonor"); total <= taken {
		t.Fatal("no method call took a leased worker")
	}
}

func TestParityLeasedMethodsFromFunctionsAndClasses(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"lease_mdonor.gb": leaseMethodDonor})
	live, taken := bytecode.ModuleLeases("lease_mdonor")
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import lease_mdonor as donor;

func viaFunction(donor.Counter c, int n): int {
    int s = 0;
    for (int i = 0; i < n; i++) {
        s = s + c.add(i);
    }
    return s;
}

class Holder {
    donor.Counter c;
    int start;
    func Holder(int v) {
        this.c = donor.Counter(v);
        this.start = this.c.add(1);
    }
    func run(int n): int {
        int s = this.start;
        for (int i = 0; i < n; i++) {
            s = s + this.c.add(i);
        }
        return s;
    }
}

let c = donor.Counter(1);
io.println(viaFunction(c, 10));
let h = Holder(5);
io.println(h.run(10));
io.println(viaFunction(h.c, 3));
`)
	if ev != "55\n101\n18\n" || vm != ev {
		t.Fatalf("evaluator %q, vm %q", ev, vm)
	}
	if _, total := bytecode.ModuleLeases("lease_mdonor"); total <= taken {
		t.Fatal("no method call took a leased worker")
	}
	if got, _ := bytecode.ModuleLeases("lease_mdonor"); got != live {
		t.Fatalf("live leased workers %d after the run, want %d", got, live)
	}
}

func TestParityLeasedMethodsFromConcurrentTasks(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"lease_mdonor.gb": leaseMethodDonor})
	live, _ := bytecode.ModuleLeases("lease_mdonor")
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import async;
import lease_mdonor as donor;

func work(int start): any {
    let c = donor.Counter(start);
    return async.run(func(): int {
        int s = 0;
        for (int i = 0; i < 200; i++) {
            s = s + c.add(i);
        }
        return s;
    });
}

let tasks = [];
for (int t = 0; t < 16; t++) {
    tasks.push(work(t));
}
int total = 0;
for (task in tasks) {
    total = total + (async.await(task) as int);
}
io.println(total);
`)
	if ev != "342400\n" || vm != ev {
		t.Fatalf("evaluator %q, vm %q", ev, vm)
	}
	if got, _ := bytecode.ModuleLeases("lease_mdonor"); got != live {
		t.Fatalf("live leased workers %d after the run, want %d", got, live)
	}
}
