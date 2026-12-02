package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const incrementTargetsSource = `import io;

func twice(int v): int { return v * 2; }

class Counter {
    int level = 0;
    decimal amount = 1.5;
    ?int maybe = null;
    @twice int doubled = 1;
    static int made = 0;
    @twice static int scaled = 1;

    func Counter() {
        Counter.made++;
        this.level++;
    }

    func bump(): int { return ++this.level; }
    func drop(): int { return this.level--; }
}

class Sub extends Counter {
    func Sub() {
        parent();
        --this.level;
    }
}

class Recorder {
    list<string> log = [];
    dict<string, any> values = {"n": 10};
    func __get(string name): any {
        this.log.push("get " + name);
        return this.values[name];
    }
    func __set(string name, any value): void {
        this.log.push("set " + name + "=" + "${value}");
        this.values[name] = value;
    }
}

let calls = 0;
let target = Counter();
func receiver(): Counter {
    calls++;
    return target;
}
func key(): int {
    calls++;
    return 1;
}
func failure(any fn): string {
    try {
        fn();
    } catch (Error e) {
        return "${typeof(e)}: ${e.message}";
    }
    return "none";
}

let c = Counter();
io.println("${c.level++} ${c.level} ${++c.level} ${c.level--} ${--c.level}");
io.println("${c.bump()} ${c.drop()} ${c.level}");
let s = Sub();
s.level++;
io.println("${s.level} ${Sub.made++} ${++Sub.made} ${Counter.made}");
c.amount++;
c.doubled = 1;
c.doubled++;
Counter.scaled = 1;
Counter.scaled++;
io.println("${c.amount} ${c.doubled} ${Counter.scaled}");
int i = 5;
decimal d = 0.5;
any a = 1;
io.println("${i++} ${++i} ${d++} ${--d} ${a++} ${a}");
let xs = [1, 2, 3];
let dd = {"k": 5};
io.println("${xs[1]++} ${++xs[2]} ${xs[-1]--} ${dd["k"]--} ${--dd["k"]} ${xs} ${dd}");
receiver().level++;
++receiver().level;
let ys = [10, 20];
ys[key()]++;
io.println("${calls} ${target.level} ${ys}");
let rows = [[1, 2], [3, 4]];
int j = 0;
rows[j++][j++]++;
io.println("${rows} ${j}");
let r = Recorder();
io.println("${r.n++} ${--r.n} ${r.log}");
io.println(failure(() => { c.maybe++; }));
io.println(failure(() => { xs[9]--; }));
`

func TestIncrementTargetsParity(t *testing.T) {
	ev, vm := parityOutputs(t, incrementTargetsSource)
	if ev != vm {
		t.Fatalf("increment targets diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "1 2 3 3 1\n2 2 1\n1 3 5 5\n2.5 6 6\n5 7 0.5 0.5 1 2\n2 4 4 5 3 [1, 3, 3] {\"k\": 3}\n3 3 [10, 21]\n[[1, 3], [3, 4]] 2\n10 10 [\"get n\", \"set n=11\", \"get n\", \"set n=10\"]\nTypeError: unsupported operands for +: null and int\nValueError: list index out of range\n"
	if ev != want {
		t.Fatalf("increment targets output\ngot:\n%s\nwant:\n%s", ev, want)
	}
}

const incrementTargetsDonor = `module incdonor;

func twice(int v): int { return v * 2; }

export class Meter {
    int reading = 0;
    @twice static int doubled = 1;
    static int instances = 0;
    func Meter() { Meter.instances++; }
    func tick(): int { return this.reading++; }
}

export class SubMeter extends Meter {
    func tock(): int { return ++this.reading; }
}

export let shared = [1, 2];
`

func TestIncrementTargetsCrossModuleParity(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "incdonor.gb"), []byte(incrementTargetsDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import incdonor as donor;

class Local extends donor.SubMeter {
    func two(): int {
        this.reading++;
        return ++this.reading;
    }
}

let m = donor.Meter();
let l = Local();
io.println("${m.reading++} ${++m.reading} ${m.tick()} ${l.tock()} ${l.two()} ${l.tick()}");
io.println("${donor.Meter.instances++} ${++donor.SubMeter.instances} ${Local.instances}");
donor.Meter.doubled++;
io.println("${donor.Meter.doubled} ${donor.shared[0]++} ${--donor.shared[1]} ${donor.shared}");
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != vm {
		t.Fatalf("cross-module increments diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "0 2 2 1 3 3\n2 4 4\n6 1 1 [2, 1]\n"
	if ev != want {
		t.Fatalf("cross-module increments output\ngot:\n%s\nwant:\n%s", ev, want)
	}
}
