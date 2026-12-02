package bytecode_test

import "testing"

const crossModuleFastPathDonor = `module xfp_donor;

int counter = 0;

export func get(int a): int { return a + 1; }
export func twice(float x): float { return x + x; }
export func plus(decimal d): decimal { return d + 0.5; }
export func bump(): int {
    counter = counter + 1;
    return counter;
}
export func count(): int { return counter; }
export func apply(any f, int v): any { return f(v); }
export func total(list<int> xs): int {
    int s = 0;
    for (x in xs) {
        s = s + x;
    }
    return s;
}
export func boom(int v): int { throw ValueError("boom ${v}"); }
export func reenter(any cb): int { return cb() + get(1); }
export async func later(int v): int { return v * 2; }

export class Box {
    int v;
    func Box(int v) { this.v = v; }
    func get(int x): int { return this.v + x; }
    func scaled(float f): float { return this.v * f; }
    func add(int x): int { return this.v + x; }
    func add(string s): string { return s + "${this.v}"; }
    func incr(): int {
        counter = counter + 1;
        return counter;
    }
    func fail(int x): int { throw ValueError("box ${x}"); }
}

export class Other {
    func get(int x): int { return x * 100; }
}

export class Holder<T> {
    T value;
    func Holder(T value) { this.value = value; }
    func put(T v): T {
        this.value = v;
        return v;
    }
}
`

func TestParityCrossModuleFunctionFastPath(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"xfp_donor.gb": crossModuleFastPathDonor})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import xfp_donor;

int total = 0;
for (int i = 0; i < 5; i++) {
    total = total + xfp_donor.get(i);
}
io.println(total);
io.println(xfp_donor.twice(3));
io.println(xfp_donor.plus(2));
io.println(xfp_donor.bump());
io.println(xfp_donor.bump());
io.println(xfp_donor.count());
io.println(xfp_donor.apply(func(int v): int { return v * 3; }, 4));
let xs = [1, 2, 3];
io.println(xfp_donor.total(xs));
io.println(xfp_donor.reenter(func(): int { return xfp_donor.bump(); }));
io.println(xfp_donor.count());
io.println(await xfp_donor.later(21));
try {
    xfp_donor.boom(7);
} catch (ValueError e) {
    io.println(e.message);
}
try {
    xfp_donor.get("x");
} catch (TypeError e) {
    io.println(e.message);
}
`)
	want := "15\n6\n2.5\n1\n2\n2\n12\n6\n5\n3\n42\nboom 7\nget expects int for parameter 'a', got string\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityCrossModuleMethodFastPath(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"xfp_donor.gb": crossModuleFastPathDonor})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import xfp_donor;

class Local extends xfp_donor.Box {
    func Local(int v) { parent(v); }
    func get(int x): int { return x - 1; }
}

let b = xfp_donor.Box(3);
let o = xfp_donor.Other();
int total = 0;
for (int i = 0; i < 4; i++) {
    total = total + b.get(i) + o.get(i);
}
io.println(total);
io.println(b.scaled(2));
io.println(b.add(4));
io.println(b.add("n"));
io.println(b.incr());
io.println(b.incr());
io.println(xfp_donor.count());
let l = Local(5);
io.println(l.get(10));
io.println(l.add(10));
let h = xfp_donor.Holder<float>(1);
io.println(h.put(2));
try {
    b.fail(9);
} catch (ValueError e) {
    io.println(e.message);
}
try {
    b.get("y");
} catch (TypeError e) {
    io.println(e.message);
}
`)
	want := "618\n6\n7\nn3\n1\n2\n2\n9\n15\n2\nbox 9\nBox.get expects int for parameter 'x', got string\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityCrossModuleFastPathConcurrentTasks(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"xfp_donor.gb": crossModuleFastPathDonor})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import xfp_donor;

async func work(int n): int {
    let b = xfp_donor.Box(n);
    int s = 0;
    for (int i = 0; i < 50; i++) {
        s = s + xfp_donor.get(i) + b.get(i);
    }
    return s;
}

let tasks = [work(1), work(2), work(3), work(4)];
int sum = 0;
for (t in tasks) {
    sum = sum + await t;
}
io.println(sum);
`)
	want := "10500\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
