package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const slotFieldsDonor = `module sfdonor;

export class Base {
    int x;
    string tag = "base";
    func Base(int x) { this.x = x; }
    func describe(): string { return "${this.tag}:${this.x}"; }
}
`

const slotFieldsSource = `import io;
import async;
import async.sync as sync;
import json;
import clone;
import reflect;
import sfdonor;

interface Named {
    string name;
    func label(): string { return "<" + this.name + ">"; }
}

class Point {
    int x;
    int y = 7;
    func Point(int x) { this.x = x; }
}

class Point3 extends Point {
    int z;
    func Point3(int x, int z) {
        parent(x);
        this.z = z;
    }
}

class Tagged extends sfdonor.Base implements Named {
    list<string> notes = [];
    func Tagged(int x, string name) {
        parent(x);
        this.name = name;
        this.notes.push(name);
    }
}

class Bag {
    dict<string, int> extra = {};
    func __get(string key): int { return key in this.extra ? this.extra[key] : -1; }
    func __set(string key, int value): void { this.extra[key] = value; }
}

@immutable
class Fixed {
    int v;
    func Fixed(int v) { this.v = v; }
}

class Failure extends Error {
    int code;
    func Failure(string message, int code) {
        parent(message);
        this.code = code;
    }
}

class Counter {
    int hits = 0;
    list<int> seen = [];
    func Counter() {}
}

let p = Point3(1, 3);
p.y = p.y + p.x;
io.println("${p.x} ${p.y} ${p.z}");

let t = Tagged(4, "ann");
io.println("${t.describe()} ${t.label()} ${t.notes}");
t.tag = "local";
io.println(t.describe());

reflect.setField(p, "extra", "dyn");
io.println("${reflect.getField(p, "extra")} ${reflect.getField(p, "z")} ${reflect.getField(p, "missing")}");

let b = Bag();
b.count = 5;
io.println("${b.count} ${b.other}");

let f = Fixed(2);
try {
    f.v = 3;
} catch (Error e) {
    io.println(e.class);
}

try {
    throw Failure("bad", 42);
} catch (Failure e) {
    io.println("${e.message} ${e.code}");
}

let copy = clone.deep(t);
copy.notes.push("copy");
copy.x = 99;
io.println("${t.notes} ${t.x} ${copy.notes} ${copy.x} ${copy.label()}");

io.println(Point(1) == Point(1));
io.println(Point(1) == Point(2));
io.println(json.stringify(Point3(5, 6)));


let counter = Counter();
let m = sync.Mutex();
let tasks = [];
for (int i = 0; i < 8; i++) {
    let n = i;
    tasks.push(async.run(() => {
        m.lock();
        try {
            counter.hits = counter.hits + n;
            counter.seen.push(n);
        } finally {
            m.unlock();
        }
        return n;
    }));
}
int total = 0;
for (task in tasks) {
    total = total + task.await();
}
io.println("${counter.hits} ${counter.seen.length()} ${total}");
`

const slotFieldsWant = `1 8 3
base:4 <ann> ["ann"]
local:4
dyn 3 null
5 -1
ImmutableError
bad 42
["ann"] 4 ["ann", "copy"] 99 <ann>
true
false
{"x":5,"y":7,"z":6}
28 8 28
`

func TestSlotFields_MatchOnBothBackends(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sfdonor.gb"), []byte(slotFieldsDonor), 0o644); err != nil {
		t.Fatal(err)
	}

	ev, vm := parityOutputsModulesDir(t, dir, slotFieldsSource)

	if ev != slotFieldsWant || vm != slotFieldsWant {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, slotFieldsWant)
	}
}
