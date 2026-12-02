package bytecode_test

import "testing"

const methodSiteDonor = `module sitedonor;

export class Shape {
    int side;
    func Shape(int side) { this.side = side; }
    func area(): int { return this.side * this.side; }
    func describe(): string { return "shape ${this.area()}"; }
    func scaled(int k): int { return this.side * k; }
}

export class Square extends Shape {
    func Square(int side) { parent(side); }
    func area(): int { return this.side * this.side * 10; }
}

export func describeAll(list<Shape> shapes): string {
    string out = "";
    for (s in shapes) { out = out + s.describe() + ";"; }
    return out;
}
`

const methodSiteMain = `import io;
import sitedonor;

func trace(any next): any {
    return func(int n): string { return "traced:" + (next(n) as string); };
}

interface Named {
    func label(): string { return "named:" + this.name(); }
    func name(): string;
}

export class Base implements Named {
    int v;
    func Base(int v) { this.v = v; }
    func get(): int { return this.v; }
    func add(int x): int { return this.v + x; }
    func scale(float f): float { return this.v * f; }
    func pick(int x): string { return "int"; }
    func pick(string x): string { return "string"; }
    func name(): string { return "base"; }
    func step(int i): int { return 1; }
    func run(int n): int {
        int total = 0;
        for (int i = 0; i < n; i++) { total = total + this.step(i); }
        return total;
    }
    @trace
    func doubled(int n): string { return "${n * 2}"; }
    async func later(): int { return this.v; }
    func gen(): generator<int> { yield this.v; }
    func opt(int a, int b = 5): int { return a + b; }
    func many(int ... xs): int { return xs.length(); }
}

class Sub extends Base {
    func Sub(int v) { parent(v); }
    func get(): int { return this.v * 10; }
    func step(int i): int { return 2; }
    func name(): string { return "sub"; }
}

class Leaf extends Sub {
    func Leaf(int v) { parent(v); }
}

class Magic {
    func __call(string name, list<any> args): string { return "magic ${name} ${args.length()}"; }
}

export class Box<T> {
    T value;
    func Box(T value) { this.value = value; }
    func put(T v): void { this.value = v; }
    func take(): T { return this.value; }
}

class LocalShape extends sitedonor.Shape {
    func LocalShape(int s) { parent(s); }
    func perimeter(): int { return this.side * 4; }
    func scaled(): int { return -this.side; }
}

func errorOf(callable body): string {
    try { body(); return "ok"; } catch (Error e) { return e.message; }
}

list<Base> objs = [Base(1), Sub(2), Leaf(3), Base(4), Leaf(5)];
for (o in objs) {
    io.println("${o.get()} ${o.add(1)} ${o.label()} ${o.run(3)}");
}
let b = Base(3);
for (int i = 0; i < 3; i++) {
    io.println("${b.add(i)} ${b.scale(2)} ${typeof(b.scale(2))} ${b.doubled(i)} ${b.opt(i)} ${b.many(i, i)}");
}
for (v in [1, "a", 2, "b"]) { io.println(b.pick(v)); }
any ab = b;
any bad = "x";
for (int i = 0; i < 2; i++) {
    io.println(ab.add(i));
    io.println(errorOf(func(): void { ab.add(bad); }));
    io.println(errorOf(func(): void { ab.add(1, 2); }));
    io.println(errorOf(func(): void { ab.nope(); }));
}
list<any> targets = [Base(7), Magic(), Sub(8), Magic()];
for (t in targets) { io.println(t.get()); }
let box = Box<int>(1);
any loose = box;
for (int i = 0; i < 2; i++) { box.put(i); io.println(box.take()); }
io.println(errorOf(func(): void { loose.put(bad); }));
list<sitedonor.Shape> shapes = [sitedonor.Shape(2), LocalShape(3), sitedonor.Square(2), sitedonor.Shape(4)];
for (s in shapes) { io.println("${s.area()} ${s.describe()}"); }
let local = LocalShape(5);
for (int i = 0; i < 2; i++) { io.println("${local.perimeter()} ${local.area()} ${local.scaled()} ${local.scaled(2)}"); }
io.println(sitedonor.describeAll([sitedonor.Shape(2), sitedonor.Square(2), sitedonor.Shape(3)]));
let f = b.get;
for (int i = 0; i < 2; i++) {
    io.println(f());
    let task = b.later();
    io.println("${typeof(task)} ${await task}");
    for (x in b.gen()) { io.println(x); }
}
`

const methodSiteWant = `1 2 named:base 3
20 3 named:sub 6
30 4 named:sub 6
4 5 named:base 3
50 6 named:sub 6
3 6 float traced:0 5 2
4 6 float traced:2 6 2
5 6 float traced:4 7 2
int
string
int
string
3
Base.add expects int for parameter 'x', got string
no matching overload for Base.add
unknown method Base.nope
4
Base.add expects int for parameter 'x', got string
no matching overload for Base.add
unknown method Base.nope
7
magic get 0
80
magic get 0
0
1
Box.put expects int for parameter 'v', got string
4 shape 4
9 shape 9
40 shape 40
16 shape 16
20 25 -5 10
20 25 -5 10
shape 4;shape 40;shape 9;
3
Task 3
3
3
Task 3
3
`

func TestMethodSiteCacheParity(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"sitedonor.gb": methodSiteDonor}, methodSiteMain)
	if ev != vm {
		t.Fatalf("evaluator/VM mismatch\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != methodSiteWant {
		t.Fatalf("unexpected output:\n%s", vm)
	}
}

func TestMethodSiteCacheThisCallParity(t *testing.T) {
	src := `import io;

export class Walker {
    int v;
    func Walker(int v) { this.v = v; }
    func step(int x): int { return this.v + x; }
    func run(int n): int {
        int total = 0;
        for (int i = 0; i < n; i++) { total = total + this.step(1) + this.step(i); }
        return total;
    }
}

class Runner extends Walker {
    func Runner(int v) { parent(v); }
    func step(int x): int { return x * 100; }
}

for (w in [Walker(3), Runner(3), Walker(1)]) { io.println(w.run(4)); }
`
	ev, vm := parityOutputs(t, src)
	if ev != vm {
		t.Fatalf("evaluator/VM mismatch\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != "34\n1000\n18\n" {
		t.Fatalf("unexpected output:\n%s", vm)
	}
}

// Tasks share one call site across worker VMs; enforced under go test -race.
func TestMethodSiteCacheConcurrentTasksParity(t *testing.T) {
	donor := `module sitetasks;

export class Counter {
    int base;
    func Counter(int base) { this.base = base; }
    func step(int i): int { return this.base + i; }
}

export class Double extends Counter {
    func Double(int base) { parent(base); }
    func step(int i): int { return (this.base + i) * 2; }
}

export func spin(Counter c, int n): int {
    int total = 0;
    for (int i = 0; i < n; i++) { total = total + c.step(i); }
    return total;
}
`
	src := `import io;
import async;
import sitetasks;

export class Local {
    int k;
    func Local(int k) { this.k = k; }
    func bump(int i): int { return this.k + i; }
}

func work(int seed): int {
    sitetasks.Counter c = seed % 2 == 0 ? sitetasks.Counter(seed) : sitetasks.Double(seed);
    let local = Local(seed);
    int total = sitetasks.spin(c, 200);
    for (int i = 0; i < 200; i++) { total = total + local.bump(i); }
    return total;
}

list<any> tasks = [];
for (int t = 0; t < 12; t++) {
    let seed = t;
    tasks.push(async.run(func(): any { return work(seed); }));
}
int sum = 0;
for (r in async.await(async.all(tasks)) as list<any>) { sum = sum + (r as int); }
io.println(sum);
io.println(work(3));
`
	ev, vm := parityModuleOutputs(t, map[string]string{"sitetasks.gb": donor}, src)
	if ev != vm {
		t.Fatalf("evaluator/VM mismatch\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != "630600\n61500\n" {
		t.Fatalf("unexpected output:\n%s", vm)
	}
}
