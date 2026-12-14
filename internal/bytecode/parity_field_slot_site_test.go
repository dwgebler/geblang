package bytecode_test

import (
	"testing"
)

const fieldSlotSiteProgram = `import io;
import async;

class A {
    int x = 1;
    int y = 2;
}

class B {
    int y = 20;
    int x = 10;
    int z = 30;
}

class Wide {
    int f1 = 1;
    int f2 = 2;
    int f3 = 3;
    int f4 = 4;
    int f5 = 5;
    int f6 = 6;
    int f7 = 7;
    int f8 = 8;
    int f9 = 9;
    int x = 100;
}

class Sub extends A {
    int w = 5;
}

class Dyn {
    dict<string, any> seen = {};
    func __get(string name): any { return "get:" + name; }
    func __set(string name, any value): void { this.seen[name] = value; }
}

class Oops extends Error {
    int x = 7;
}

class Counter {
    int n = 0;
}

func bump(any o): any {
    o.x = o.x + 1;
    return o.x;
}

list<any> objects = [A(), B(), Wide(), Sub(), A(), B(), Wide(), Sub()];
for (int round = 0; round < 3; round++) {
    list<any> got = [];
    for (o in objects) {
        got.push(bump(o));
    }
    io.println(got);
}
for (o in objects) {
    io.println(o.x);
}
Dyn d = Dyn();
for (int i = 0; i < 2; i++) {
    any dyn = d;
    dyn.x = i;
    io.println("${dyn.x} ${d.seen}");
}
Oops e = Oops("bad");
for (int i = 0; i < 2; i++) {
    io.println(bump(e));
}
try {
    throw e;
} catch (Oops caught) {
    io.println("${caught.x} ${caught.message} ${bump(caught)}");
}

Counter c = Counter();
async func work(Counter target, int times): int {
    int seen = 0;
    for (int i = 0; i < times; i++) {
        seen = seen + target.n;
        await async.sleep(0);
    }
    return seen;
}
let t1 = work(c, 50);
let t2 = work(c, 50);
for (int i = 0; i < 50; i++) {
    c.n = 1;
    await async.sleep(0);
}
int sum = (await t1) + (await t2);
io.println(sum >= 0 && sum <= 100);
io.println(c.n);
`

const fieldSlotSiteWant = `[2, 11, 101, 2, 2, 11, 101, 2]
[3, 12, 102, 3, 3, 12, 102, 3]
[4, 13, 103, 4, 4, 13, 103, 4]
4
13
103
4
4
13
103
4
get:x {"x": 0}
get:x {"x": 1}
8
9
9 bad 10
true
1
`

func TestParityFieldSlotSite_PolymorphicReadsAndWritesMatchEvaluator(t *testing.T) {
	// Act
	ev, vm := parityOutputs(t, fieldSlotSiteProgram)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if vm != fieldSlotSiteWant {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, fieldSlotSiteWant)
	}
}

func TestParityFieldSlotSite_CrossModuleInstancesShareSites(t *testing.T) {
	// Arrange
	donor := `module slot_site_donor;

export class Remote {
    int pad = 0;
    int x = 50;
}

export func touch(any o): any {
    o.x = o.x + 1;
    return o.x;
}
`
	main := `import io;
import slot_site_donor;

class Local {
    int x = 5;
}

func touch(any o): any {
    o.x = o.x + 1;
    return o.x;
}

list<any> objects = [Local(), slot_site_donor.Remote(), Local(), slot_site_donor.Remote()];
for (int round = 0; round < 2; round++) {
    list<any> here = [];
    list<any> there = [];
    for (o in objects) {
        here.push(touch(o));
        there.push(slot_site_donor.touch(o));
    }
    io.println("${here} ${there}");
}
`

	// Act
	ev, vm := parityModuleOutputs(t, map[string]string{"slot_site_donor.gb": donor}, main)

	// Assert
	if ev != vm {
		t.Fatalf("backends diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	if want := "[6, 51, 6, 51] [7, 52, 7, 52]\n[8, 53, 8, 53] [9, 54, 9, 54]\n"; vm != want {
		t.Fatalf("unexpected output\ngot:\n%s\nwant:\n%s", vm, want)
	}
}
