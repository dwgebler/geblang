package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const staticStateLedger = `module ledger;

export int total = 0;

func twice(any target): any {
    return func(any ...args): any { target(...args); return target(...args); };
}

export interface Countable {
    func tick(int n = 1): int { Ledger.count += n; total += n; return Ledger.count; }
}

export enum Coin {
    Penny, Pound;
    func spend(int n = 1): int { Ledger.count += n; return Ledger.count; }
}

export class Ledger implements Countable {
    static int count = 0;
    int seen = 0;

    func Ledger(int n = 0) { Ledger.count += 1 + n; }

    static func note(int n = 1): int { Ledger.count += n; return Ledger.count; }
    static func noteAll(int ...ns): int { for (n in ns) { Ledger.count += n; } return Ledger.count; }

    @twice
    static func noteTwice(int n = 1): int { Ledger.count += n; return Ledger.count; }

    func add(int n = 1): int { Ledger.count += n; total += n; return Ledger.count; }

    @twice
    func addTwice(int n = 1): int { Ledger.count += n; return Ledger.count; }

    async func addLater(int n = 1): int { Ledger.count += n; return Ledger.count; }
    static async func noteLater(int n = 1): int { Ledger.count += n; return Ledger.count; }

    func steps(): any { Ledger.count += 1; yield Ledger.count; Ledger.count += 1; yield Ledger.count; }

    func addViaHelper(int n): int { return this.add(n: n); }
}

export func bump(int n = 1): int { total += n; Ledger.count += n; return total; }

@twice
export func bumpTwice(int n = 1): int { total += n; Ledger.count += n; return total; }

export func mapper(int x): int { Ledger.count += x; return x; }

export func count(): int { return Ledger.count; }

export func totalNow(): int { return total; }
`

const staticStateRelay = `module relay;
import ledger;

export func relay(int n): int {
    ledger.Ledger.note(n: n);
    ledger.Ledger(n: n);
    return ledger.bump(n: n);
}
`

const staticStateMain = `import io;
import reflect;
import ledger;
import relay;
from ledger import Ledger, Coin;

func show(string label): void {
    io.println("${label} ${Ledger.count} ${ledger.count()} ${ledger.totalNow()}");
}

class Branch extends Ledger {
    func Branch() { parent(n: 1); }
    func add(int n = 1): int { return parent.add(n: n + 1); }
    func addPos(int n): int { return parent.add(n); }
}

Ledger.note(n: 2);
show("static named");
Ledger.note(2);
show("static positional");
Ledger.note();
show("static default");
list<int> ns = [1, 2];
Ledger.noteAll(...ns);
show("static spread");
Ledger.noteTwice(n: 1);
show("static decorated named");
Ledger.noteTwice(1);
show("static decorated");
Ledger l = Ledger(n: 1);
show("ctor named");
Ledger(1);
show("ctor positional");
any cls = Ledger;
cls(2);
show("ctor via any");
l.add(n: 2);
show("method named");
l.add(2);
show("method positional");
l.addTwice(n: 1);
show("method decorated named");
l.addViaHelper(3);
show("method helper");
Branch b = Branch();
show("parent ctor");
b.add(n: 1);
show("parent method named");
b.addPos(1);
show("parent method positional");
let mv = l.add;
mv(n: 1);
mv(1);
show("method value");
let sv = Ledger.note;
sv(n: 1);
sv(1);
show("static method value");
reflect.method(Ledger, "add")(l, n: 1);
show("reflect method");
reflect.staticMethod(Ledger, "note")(n: 1);
show("reflect static");
l.tick(n: 1);
b.tick(1);
show("interface default");
Coin.Penny.spend(n: 1);
Coin.Pound.spend(1);
show("enum method");
await l.addLater(n: 1);
await Ledger.noteLater(n: 1);
show("async");
for (v in l.steps()) { }
show("generator");
[1, 2].map(ledger.mapper);
show("native callback");
[1].map(func(int x): int { return Ledger.note(n: x); });
show("native callback closure");
ledger.bump(n: 1);
ledger.bump(1);
show("function named");
ledger.bumpTwice(n: 1);
show("function decorated named");
let fv = ledger.bump;
fv(n: 1);
show("function value");
Ledger.count += 5;
show("compound here");
relay.relay(2);
show("relay");
`

const staticStateWant = `static named 2 2 0
static positional 4 4 0
static default 5 5 0
static spread 8 8 0
static decorated named 10 10 0
static decorated 12 12 0
ctor named 14 14 0
ctor positional 16 16 0
ctor via any 19 19 0
method named 21 21 2
method positional 23 23 4
method decorated named 25 25 4
method helper 28 28 7
parent ctor 30 30 7
parent method named 32 32 9
parent method positional 33 33 10
method value 35 35 12
static method value 37 37 12
reflect method 38 38 13
reflect static 39 39 13
interface default 41 41 15
enum method 43 43 15
async 45 45 15
generator 47 47 15
native callback 50 50 15
native callback closure 51 51 15
function named 53 53 17
function decorated named 55 55 19
function value 56 56 20
compound here 61 61 20
relay 68 68 22
`

func writeStaticStateModules(t *testing.T, modules map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range modules {
		if err := os.WriteFile(filepath.Join(dir, name+".gb"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCrossModuleStaticWritesSurviveEveryCallPathParity(t *testing.T) {
	dir := writeStaticStateModules(t, map[string]string{"ledger": staticStateLedger, "relay": staticStateRelay})
	ev, vm := parityOutputsModulesDir(t, dir, staticStateMain)
	if ev != staticStateWant {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, staticStateWant)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}

func TestCrossModuleStaticNamedArgWriteParity(t *testing.T) {
	dir := writeStaticStateModules(t, map[string]string{"lib": `module lib;
export class Ledger {
    static int count = 0;
    static func note(int n = 1): int { Ledger.count += n; return Ledger.count; }
}
`})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
from lib import Ledger;
Ledger.note(n: 4);
io.println(Ledger.count);
Ledger.note(4);
io.println(Ledger.count);
`)
	if ev != "4\n8\n" || vm != ev {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, "4\n8\n")
	}
}

func TestCrossModuleParentConstructorStaticWriteParity(t *testing.T) {
	dir := writeStaticStateModules(t, map[string]string{"base": `module base;
export class Item {
    static int made = 0;
    func Item() { Item.made += 1; }
}
`})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
from base import Item;
class Gift extends Item { func Gift() { parent(); } }
class Box extends Gift { func Box() { parent(); } }
Item();
Gift();
Box();
io.println(Item.made);
`)
	if ev != "3\n" || vm != ev {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, "3\n")
	}
}

func TestStaticWritesInWrapperCallPathsParity(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
func twice(any target): any {
    return func(any ...args): any { target(...args); return target(...args); };
}
class Box {
    static int count = 0;
    @twice
    static func noteTwice(int n = 1): int { Box.count += n; return Box.count; }
    @twice
    func addTwice(int n = 1): int { Box.count += n; return Box.count; }
    func steps(): any { Box.count += 1; yield Box.count; }
    async func later(): int { Box.count += 1; return Box.count; }
}
func addTen(): void { Box.count += 10; }
func deferred(): void { defer addTen(); }
Box.noteTwice(n: 1);
io.println(Box.count);
Box().addTwice(1);
io.println(Box.count);
for (v in Box().steps()) {}
io.println(Box.count);
await Box().later();
io.println(Box.count);
deferred();
io.println(Box.count);
[1, 2].map(func(int x): int { Box.count += x; return x; });
io.println(Box.count);
`)
	want := "2\n4\n5\n6\n16\n19\n"
	if ev != want || vm != ev {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
