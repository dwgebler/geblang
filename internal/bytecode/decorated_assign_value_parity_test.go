package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const decoratedAssignValueSource = `import io;

func twice(int v): int { return v * 2; }
func plus(int n, int v): int { return v + n; }

class K {
    @twice int d;
    @plus(1) @twice int st;
    @twice static int s;
    decimal dec = 0;
    static decimal sdec = 0;

    func setD(int v): int { return this.d = v; }
    func addD(int v): int { return this.d += v; }
    static func setS(int v): int { return K.s = v; }
}

class Sub extends K {}

class Sink {
    func __set(string name, any value): void {}
}

K k = K();
let a = (k.d = 1);
let b = (k.d += 1);
let c = ++k.d;
let d = k.d++;
let e = --k.d;
let f = k.d--;
io.println("${a} ${b} ${c} ${d} ${e} ${f} ${k.d}");
let g = (K.s = 5);
let h = (K.s += 1);
let i = ++K.s;
let j = K.s--;
io.println("${g} ${h} ${i} ${j} ${K.s}");
let l = (k.st = 4);
let m = (k.st -= 1);
io.println("${l} ${m}");
Sub sb = Sub();
any held = sb;
any cls = Sub;
io.println("${sb.setD(3)} ${sb.addD(1)} ${K.setS(2)} ${held.d = 1} ${cls.s = 3} ${Sub.s *= 2}");
let n = (k.dec = 1);
let o = (K.sdec = 2);
io.println("${n} ${typeof(n)} ${o} ${typeof(o)} ${Sink().x = 9}");
`

func TestDecoratedAssignValueParity(t *testing.T) {
	ev, vm := parityOutputs(t, decoratedAssignValueSource)
	if ev != vm {
		t.Fatalf("decorated assignment values diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "2 6 14 14 58 58 114\n10 22 46 46 90\n9 17\n6 14 4 2 6 24\n1.0 decimal 2.0 decimal 9\n"
	if ev != want {
		t.Fatalf("decorated assignment values output\ngot:\n%s\nwant:\n%s", ev, want)
	}
}

const decoratedAssignValueDonor = `module davdonor;

func twice(int v): int { return v * 2; }

export class Meter {
    @twice int scaled;
    @twice static int doubled;
    func bump(): int { return this.scaled += 1; }
}

export class SubMeter extends Meter {}
`

func TestDecoratedAssignValueCrossModuleParity(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "davdonor.gb"), []byte(decoratedAssignValueDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import davdonor as donor;

class Local extends donor.SubMeter {
    func set(int v): int { return this.scaled = v; }
}

let m = donor.Meter();
let a = (m.scaled = 1);
let b = (m.scaled += 1);
let c = m.bump();
let d = (donor.Meter.doubled = 2);
let e = (donor.SubMeter.doubled += 1);
let l = Local();
let f = l.set(3);
let g = ++l.scaled;
let h = l.scaled++;
io.println("${a} ${b} ${c} ${d} ${e} ${f} ${g} ${h} ${l.scaled}");
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != vm {
		t.Fatalf("cross-module decorated assignment values diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "2 6 14 4 10 6 14 14 30\n"
	if ev != want {
		t.Fatalf("cross-module decorated assignment values output\ngot:\n%s\nwant:\n%s", ev, want)
	}
}
