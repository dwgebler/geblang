package bytecode_test

import (
	"testing"

	"geblang/internal/bytecode"
)

const leaseInheritedDonor = `module lease_idonor;

int writes = 0;

export func doubled(any f): any { return func(int v): int { return (f(v) as int) * 2; }; }

export class Base {
    int v;
    func Base(int v) { this.v = v; }
    func get(): int { return this.v; }
    func add(int x): int { return this.v + x; }
    func twice(float x): float { return x + x; }
    func scaled(int a, int factor = 10): int { return a * factor; }
    func pick(int x): string { return "int"; }
    func pick(string x): string { return "string"; }
    func describe(): string { return "base " + this.name(); }
    func name(): string { return "Base"; }
    func bump(): int {
        writes = writes + 1;
        this.v = this.v + 1;
        return writes;
    }
    func fail(int x): int {
        writes = writes + x;
        throw ValueError("fail ${x}");
    }
    @doubled
    func wrapped(int x): int { return x + 1; }
    func counting(int n): any {
        for (int i = 0; i < n; i++) {
            yield i;
        }
    }
}

export class Holder<T> {
    T item;
    func Holder(T item) { this.item = item; }
    func get(): T { return this.item; }
}

export interface Greeter {
    func label(): string;
    func greet(int times): string {
        string s = "";
        for (int i = 0; i < times; i++) {
            s = s + this.label();
        }
        return s;
    }
    func shout(float x): float { return x * 2; }
}

export interface Boxed<T> {
    func item(): T;
    func describe(): string { return "boxed ${this.item()}"; }
}

export func writesSoFar(): int { return writes; }
`

func TestParityLeasedInheritedMembers(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"lease_idonor.gb": leaseInheritedDonor})
	live, taken := bytecode.ModuleLeases("lease_idonor")
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import lease_idonor as donor;

class Child extends donor.Base {
    func Child(int v) { parent(v); }
    func name(): string { return "Child"; }
}
class GrandChild extends Child {
    func GrandChild(int v) { parent(v); }
    func add(int x): int { return 1000 + x; }
}
class StrHolder extends donor.Holder<string> {
    func StrHolder(string s) { parent(s); }
}
class Hello implements donor.Greeter {
    string word;
    func Hello(string word) { this.word = word; }
    func label(): string { return this.word; }
}
class Loud implements donor.Greeter {
    func label(): string { return "L"; }
    func greet(int times): string { return "own ${times}"; }
}
class IntBox implements donor.Boxed<int> {
    func item(): int { return 5; }
}

let c = Child(3);
int total = 0;
for (int i = 0; i < 20; i++) {
    total = total + c.add(i) + c.get();
}
io.println(total);
io.println("${c.twice(1.25 as float)} ${typeof(c.twice(1.25 as float))}");
io.println("${c.scaled(3)} ${c.scaled(3, 2)}");
io.println("${c.pick(1)} ${c.pick("a")}");
io.println(c.wrapped(4));
io.println(c.describe());
int seen = 0;
for (v in c.counting(4)) {
    seen = seen + v;
}
io.println(seen);
let g = GrandChild(2);
for (int i = 0; i < 2; i++) {
    io.println("${g.add(1)} ${g.get()} ${g.describe()}");
}
io.println(StrHolder("s").get());
for (int i = 0; i < 5; i++) {
    c.bump();
}
io.println("${donor.writesSoFar()} ${c.get()}");
for (int i = 0; i < 2; i++) {
    try {
        c.add("x" as any);
    } catch (Error e) {
        io.println(e.message);
    }
    try {
        c.fail(i + 1);
    } catch (ValueError e) {
        io.println(e.message);
    }
}
io.println(donor.writesSoFar());
let h = Hello("ab");
for (int i = 0; i < 3; i++) {
    io.println(h.greet(i));
}
io.println(h.shout(1.25 as float));
io.println("${Loud().greet(2)} ${Loud().shout(1.5 as float)}");
try {
    h.greet("x" as any);
} catch (Error e) {
    io.println(e.message);
}
io.println(IntBox().describe());
func viaFunction(Child k, int n): int {
    int s = 0;
    for (int i = 0; i < n; i++) {
        s = s + k.add(i);
    }
    return s;
}
io.println(viaFunction(c, 10));
io.println([1, 2].map(func(int v): int { return c.add(v); }));
`)
	want := "310\n2.5 float\n30 6\nint string\n10\nbase Child\n6\n" +
		"1001 2 base Child\n1001 2 base Child\ns\n5 8\n" +
		"Base.add expects int for parameter 'x', got string\nfail 1\nBase.add expects int for parameter 'x', got string\nfail 2\n8\n" +
		"\nab\nabab\n2.5\nown 2 3\nHello.greet expects int for parameter 'times', got string\nboxed 5\n125\n[9, 10]\n"
	if ev != want || vm != ev {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
	if _, total := bytecode.ModuleLeases("lease_idonor"); total <= taken {
		t.Fatal("no inherited call took a leased worker")
	}
	if got, _ := bytecode.ModuleLeases("lease_idonor"); got != live {
		t.Fatalf("live leased workers %d after the run, want %d", got, live)
	}
}

func TestParityLeasedInheritedFromConcurrentTasks(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"lease_idonor.gb": leaseInheritedDonor})
	live, _ := bytecode.ModuleLeases("lease_idonor")
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import async;
import lease_idonor as donor;

class Child extends donor.Base {
    func Child(int v) { parent(v); }
}
func work(int start): any {
    let c = Child(start);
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
	if got, _ := bytecode.ModuleLeases("lease_idonor"); got != live {
		t.Fatalf("live leased workers %d after the run, want %d", got, live)
	}
}
