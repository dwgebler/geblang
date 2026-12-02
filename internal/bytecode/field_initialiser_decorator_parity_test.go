package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const fieldInitialiserDecoratorSource = `import io;

list<string> trail = [];
func twice(int v): int { trail.push("twice ${v}"); return v * 2; }
func plus(int n, int v): int { trail.push("plus ${v}"); return v + n; }
func atMost(int max, int v): int {
    if (v > max) {
        throw ValueError("too big");
    }
    return v;
}
func five(): int { trail.push("five"); return 5; }

class Box {
    @twice int lit = 1;
    @plus(10) @twice int computed = five();
    @Meta.note int meta = 4;
    @twice int unset;
    int plain = 7;
    @twice ?int maybe = 3;
}

class Sub extends Box {
    @plus(100) int extra = 1;
}

class Capped {
    @atMost(3) int level = 9;
}

let b = Box();
io.println("${b.lit} ${b.computed} ${b.meta} ${b.unset} ${b.plain} ${b.maybe}");
io.println(trail);
let s = Sub();
io.println("${s.lit} ${s.computed} ${s.extra}");
try {
    Capped();
} catch (ValueError e) {
    io.println("ValueError: ${e.message}");
}
`

func TestFieldInitialiserDecoratorParity(t *testing.T) {
	ev, vm := parityOutputs(t, fieldInitialiserDecoratorSource)
	if ev != vm {
		t.Fatalf("field initialiser decorators diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "2 20 4 null 7 6\n[\"twice 1\", \"five\", \"twice 5\", \"plus 10\", \"twice 3\"]\n2 20 101\nValueError: too big\n"
	if ev != want {
		t.Fatalf("field initialiser decorators output\ngot:\n%s\nwant:\n%s", ev, want)
	}
}

const fieldInitialiserDecoratorDonor = `module fidonor;

func twice(int v): int { return v * 2; }
func seed(): int { return 4; }

export class Meter {
    @twice int scaled = 2;
    @twice int computed = seed();
    @Meta.note int meta = 1;
}

export class SubMeter extends Meter {}

export func make(): Meter { return SubMeter(); }

func refuse(int v): int { throw ValueError("refused"); }

export class Bad {
    @refuse int n = 1;
}
`

func TestFieldInitialiserDecoratorCrossModuleParity(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fidonor.gb"), []byte(fieldInitialiserDecoratorDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import fidonor as donor;

func triple(int v): int { return v * 3; }

class Local extends donor.SubMeter {
    @triple int own = 2;
}

let m = donor.Meter();
let made = donor.make();
let l = Local();
io.println("${m.scaled} ${m.computed} ${m.meta} ${made.scaled} ${l.scaled} ${l.computed} ${l.meta} ${l.own}");

class LocalBad extends donor.Bad {}

try {
    donor.Bad();
} catch (ValueError e) {
    io.println("donor ${e.message}");
}
try {
    LocalBad();
} catch (ValueError e) {
    io.println("local ${e.message}");
}
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != vm {
		t.Fatalf("cross-module field initialiser decorators diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "4 8 1 4 4 8 1 6\ndonor refused\nlocal refused\n"
	if ev != want {
		t.Fatalf("cross-module field initialiser decorators output\ngot:\n%s\nwant:\n%s", ev, want)
	}
}
