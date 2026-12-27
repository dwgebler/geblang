package bytecode_test

import (
	"testing"

	"geblang/internal/bytecode"
)

const leaseValueDonor = `module lease_vdonor;

int counter = 0;
string trail = "";

export func get(int a): int { return a + 1; }
export func none(): int { return 42; }
export func six(int a, int b, int c, int d, int e, int f): int { return a + b + c + d + e + f; }
export func twice(float x): float { return x + x; }
export func scaled(int a, int factor = 10): int { return a * factor; }
export func summed(int... xs): int {
    int s = 0;
    for (x in xs) {
        s = s + x;
    }
    return s;
}
export func ident<T>(T v): T { return v; }
export async func later(int v): int { return v * 2; }
export func counting(int n): any {
    for (int i = 0; i < n; i++) {
        yield i;
    }
}
export func bump(): int {
    counter = counter + 1;
    return counter;
}
export func count(): int { return counter; }
export func failAfterWrite(int v): int {
    counter = counter + v;
    throw ValueError("fail ${v}");
}
export func deferred(bool fail): int {
    defer func() { trail = trail + "d"; }();
    trail = trail + "b";
    if (fail) {
        throw ValueError("deferred");
    }
    return 1;
}
export func trailText(): string { return trail; }
export func doubled(any f): any { return func(int v): int { return (f(v) as int) * 2; }; }
@doubled
export func decorated(int v): int { return v + 1; }

export func adder(int k): any {
    return func(int a): int { return a + k; };
}
export func tally(): any {
    int n = 0;
    return func(int step): int {
        n = n + step;
        counter = counter + 1;
        return n;
    };
}
export func thrower(): any {
    return func(int v): int {
        defer func() { trail = trail + "c"; }();
        throw ValueError("closure ${v}");
    };
}
export func noArgs(): any {
    return func(): int { return counter; };
}
export func widening(): any {
    return func(float x): float { return x * 2; };
}
export func gen(): any {
    return func(int n): any {
        for (int i = 0; i < n; i++) {
            yield i * 10;
        }
    };
}
export class Util {
    static int calls = 0;
    static func triple(int x): int {
        Util.calls = Util.calls + 1;
        return x * 3;
    }
    static func twice(float x): float { return x + x; }
    static func scaled(int a, int factor = 10): int { return a * factor; }
    static func pick(int x): string { return "int"; }
    static func pick(string x): string { return "string"; }
    static func fail(int x): int {
        counter = counter + x;
        throw ValueError("static ${x}");
    }
    static func callsSoFar(): int { return Util.calls; }
}
export class SubUtil extends Util {
    static func own(): int { return 7; }
}
func first(int v): int { return v + 100; }
func second(int v): int { return v + 200; }
export any handler = first;
export func swapHandler(): void { handler = second; }
`

func TestParityLeasedFunctionAndClosureValues(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"lease_vdonor.gb": leaseValueDonor})
	live, taken := bytecode.ModuleLeases("lease_vdonor")
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import lease_vdonor as donor;

callable get = donor.get;
callable none = donor.none;
int total = 0;
for (int i = 0; i < 20; i++) {
    total = total + get(i) + none();
}
io.println(total);
let six = donor.six;
let twice = donor.twice;
let scaled = donor.scaled;
let summed = donor.summed;
let ident = donor.ident;
let later = donor.later;
let counting = donor.counting;
let decorated = donor.decorated;
io.println(six(1, 2, 3, 4, 5, 6));
io.println("${twice(1.25 as float)} ${typeof(twice(1.25 as float))}");
io.println("${scaled(3)} ${scaled(3, 2)}");
io.println("${summed()} ${summed(1, 2, 3)}");
io.println("${ident("x")} ${ident(4)}");
io.println(await later(4));
io.println(decorated(5));
int seen = 0;
for (v in counting(4)) {
    seen = seen + v;
}
io.println(seen);
for (int i = 0; i < 2; i++) {
    try {
        get("x" as any);
    } catch (Error e) {
        io.println(e.message);
    }
}
let bump = donor.bump;
for (int i = 0; i < 5; i++) {
    bump();
}
io.println(donor.count());
let fail = donor.failAfterWrite;
try {
    fail(10);
} catch (ValueError e) {
    io.println(e.message);
}
io.println(donor.count());
let deferred = donor.deferred;
io.println(deferred(false));
try {
    deferred(true);
} catch (ValueError e) {
    io.println(e.message);
}
io.println(donor.trailText());

let add3 = donor.adder(3);
int sum = 0;
for (int i = 0; i < 10; i++) {
    sum = sum + (add3(i) as int);
}
io.println(sum);
let t = donor.tally();
for (int i = 0; i < 4; i++) {
    t(i);
}
io.println("${t(10)} ${donor.count()}");
let other = donor.tally();
io.println("${other(1)} ${t(0)}");
let boom = donor.thrower();
for (int i = 0; i < 2; i++) {
    try {
        boom(i);
    } catch (ValueError e) {
        io.println(e.message);
    }
}
io.println(donor.trailText());
let zero = donor.noArgs();
io.println(zero());
let wide = donor.widening();
io.println("${wide(1.25 as float)} ${typeof(wide(1.25 as float))}");
let g = donor.gen();
int gs = 0;
for (v in g(3)) {
    gs = gs + (v as int);
}
io.println(gs);
try {
    add3("x" as any);
} catch (Error e) {
    io.println(e.message);
}
io.println(donor.handler(1));
donor.swapHandler();
io.println(donor.handler(2));
io.println([1, 2, 3].map(func(int v): int { return add3(v) as int; }));
io.println([1, 2, 3].map(get));
io.println([1, 2, 3].map(add3));

func viaFunction(any f, int n): int {
    int s = 0;
    for (int i = 0; i < n; i++) {
        s = s + (f(i) as int);
    }
    return s;
}
class Holder {
    any f;
    func Holder(any f) { this.f = f; }
    func run(int n): int { return viaFunction(this.f, n); }
}
io.println(viaFunction(get, 10));
io.println(Holder(add3).run(10));
`)
	want := "1050\n21\n2.5 float\n30 6\n0 6\nx 4\n8\n12\n6\n" +
		"get expects int for parameter 'a', got string\nget expects int for parameter 'a', got string\n" +
		"5\nfail 10\n15\n1\ndeferred\nbdbd\n75\n16 20\n1 16\nclosure 0\nclosure 1\nbdbdcc\n22\n2.5 float\n30\n" +
		"<closure> expects int for parameter 'a', got string\n101\n202\n[4, 5, 6]\n[2, 3, 4]\n[4, 5, 6]\n55\n75\n"
	if ev != want || vm != ev {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
	if got, _ := bytecode.ModuleLeases("lease_vdonor"); got != live {
		t.Fatalf("live leased workers %d after the run, want %d", got, live)
	}
	if _, total := bytecode.ModuleLeases("lease_vdonor"); total <= taken {
		t.Fatal("no value call took a leased worker")
	}
}

func TestParityLeasedValuesFromConcurrentTasks(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"lease_vdonor.gb": leaseValueDonor})
	live, _ := bytecode.ModuleLeases("lease_vdonor")
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import async;
import lease_vdonor as donor;

func work(int start): any {
    let add = donor.adder(start);
    callable get = donor.get;
    return async.run(func(): int {
        int s = 0;
        for (int i = 0; i < 200; i++) {
            s = s + (add(i) as int) + get(i);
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
	if ev != "664000\n" || vm != ev {
		t.Fatalf("evaluator %q, vm %q", ev, vm)
	}
	if got, _ := bytecode.ModuleLeases("lease_vdonor"); got != live {
		t.Fatalf("live leased workers %d after the run, want %d", got, live)
	}
}

func TestParityLeasedImportedStatics(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"lease_vdonor.gb": leaseValueDonor})
	live, taken := bytecode.ModuleLeases("lease_vdonor")
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import lease_vdonor as donor;

int total = 0;
for (int i = 0; i < 20; i++) {
    total = total + donor.Util.triple(i);
}
io.println(total);
io.println(donor.Util.callsSoFar());
io.println("${donor.Util.twice(3)} ${typeof(donor.Util.twice(3))}");
io.println("${donor.Util.scaled(3)} ${donor.Util.scaled(3, 2)}");
io.println("${donor.Util.pick(1)} ${donor.Util.pick("a")}");
for (int i = 0; i < 2; i++) {
    try {
        donor.Util.triple("x" as any);
    } catch (Error e) {
        io.println(e.message);
    }
    try {
        donor.Util.fail(i + 1);
    } catch (ValueError e) {
        io.println(e.message);
    }
}
io.println(donor.count());
io.println("${donor.SubUtil.triple(2)} ${donor.SubUtil.own()} ${donor.Util.callsSoFar()}");
func viaFunction(int n): int {
    int s = 0;
    for (int i = 0; i < n; i++) {
        s = s + donor.Util.triple(i);
    }
    return s;
}
io.println(viaFunction(10));
io.println([1, 2].map(func(int v): int { return donor.Util.triple(v); }));
`)
	want := "570\n20\n6 float\n30 6\nint string\n" +
		"Util.triple expects int for parameter 'x', got string\nstatic 1\nUtil.triple expects int for parameter 'x', got string\nstatic 2\n" +
		"3\n6 7 21\n135\n[3, 6]\n"
	if ev != want || vm != ev {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
	if _, total := bytecode.ModuleLeases("lease_vdonor"); total <= taken {
		t.Fatal("no static call took a leased worker")
	}
	if got, _ := bytecode.ModuleLeases("lease_vdonor"); got != live {
		t.Fatalf("live leased workers %d after the run, want %d", got, live)
	}
}
