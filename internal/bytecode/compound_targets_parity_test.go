package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const compoundTargetsSource = `import io;

class Box {
    int n = 1;
    decimal m = 0.5;
    ?int gap = null;
    list<int> xs = [1, 2, 3];
    static int total = 10;

    func Box() {
        this.xs[pick()] += 10;
    }

    func grow(): int {
        return this.xs[pick()] *= 2;
    }

    static func bumpTotal(): int {
        return holder().total -= 3;
    }
}

class Sub extends Box {}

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
let held = Sub();
let rec = Recorder();
let grid = [[1, 2], [3, 4]];
dict<string, int> counts = {"a": 1};
func receiver(): Box { calls++; return held; }
func pick(): int { calls++; return 1; }
func name(): string { calls++; return "a"; }
func holder(): any { calls++; return Sub; }
func row(): list<int> { calls++; return grid[1]; }
func recorder(): Recorder { calls++; return rec; }

receiver().n += 5;
receiver().m -= 0.25;
receiver().gap ??= 7;
receiver().gap ??= 9;
io.println("${calls} ${held.n} ${held.m} ${held.gap}");
calls = 0;
receiver().xs[pick()] -= 1;
row()[pick()] <<= 2;
counts[name()] |= 6;
holder().total %= 4;
io.println("${calls} ${held.xs} ${grid} ${counts} ${Box.total}");
calls = 0;
let v = (receiver().n *= 3);
let w = (row()[pick()] //= 3);
io.println("${v} ${w} ${calls}");
calls = 0;
io.println("${held.grow()} ${Box.bumpTotal()} ${calls}");
calls = 0;
recorder().n += 1;
io.println("${calls} ${rec.log}");
int j = 0;
grid[j++][j++] += 100;
io.println("${grid} ${j}");
`

func TestCompoundTargetsEvaluateOnceParity(t *testing.T) {
	ev, vm := parityOutputs(t, compoundTargetsSource)
	if ev != vm {
		t.Fatalf("compound targets diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "5 6 0.25 7\n6 [1, 11, 3] [[1, 2], [3, 16]] {\"a\": 7} 2\n18 5 3\n22 -1 2\n1 [\"get n\", \"set n=11\"]\n[[1, 102], [3, 5]] 2\n"
	if ev != want {
		t.Fatalf("compound targets output\ngot:\n%s\nwant:\n%s", ev, want)
	}
}

const compoundTargetsDonor = `module cmpdonor;

func twice(int v): int { return v * 2; }

export class Meter {
    int reading = 0;
    list<int> history = [1, 2];
    static int instances = 0;
    @twice static int scaled = 1;
}

export class SubMeter extends Meter {}

export let shared = [1, 2];
export let made = Meter();
`

func TestCompoundTargetsCrossModuleParity(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cmpdonor.gb"), []byte(compoundTargetsDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import cmpdonor as donor;

class Local extends donor.SubMeter {}

let calls = 0;
let held = Local();
func receiver(): donor.Meter { calls++; return held; }
func pick(): int { calls++; return 1; }

receiver().reading += 4;
receiver().history[pick()] *= 5;
donor.shared[pick()] -= 2;
donor.made.history[pick()] += 1;
donor.Meter.instances += 3;
donor.SubMeter.scaled += 1;
io.println("${calls} ${held.reading} ${held.history} ${donor.shared} ${donor.made.history} ${Local.instances} ${donor.Meter.scaled}");
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != vm {
		t.Fatalf("cross-module compound targets diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "5 4 [1, 10] [1, 0] [1, 3] 3 6\n"
	if ev != want {
		t.Fatalf("cross-module compound targets output\ngot:\n%s\nwant:\n%s", ev, want)
	}
}
