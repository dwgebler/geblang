package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckEnumMethodCalls(t *testing.T) {
	dir := t.TempDir()
	donor := `module edonor;
export interface Doer {
    func typed(int v): string { return "typed"; }
}
export enum Shade implements Doer {
    Dark;
    func tint(string s): string { return s; }
}
`
	if err := os.WriteFile(filepath.Join(dir, "edonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "main.gb")
	prelude := `import edonor;
from edonor import Shade;
interface Worker {
    func typed(int v): string { return "typed"; }
}
enum Mode implements Worker {
    On, Off;
    func label(string s): string { return s; }
}
enum Level: int {
    Low = 1;
}
enum Shape {
    Circle(int), Square;
    func area(): int { return 1; }
}
Mode m = Mode.Off;
`
	valid := prelude + `let a = Mode.On.typed(1);
let b = m.label(s: "x");
let c = Mode.values();
let d = Mode.fromName("On");
let e = Level.from(1);
let f = Level.tryFrom(2);
let g = Shape.Circle(2).area();
let h = edonor.Shade.Dark.tint("t");
let i = Shade.Dark.typed(1);
let j = edonor.Shade.values();
let k = Shade.values();
let l = Level.Low.value;
let n = m.variant;
`
	if _, diags := Source(file, valid, classCheckOpts(dir)); hasError(diags) {
		t.Fatalf("valid enum calls must pass: %v", diags)
	}
	cases := map[string]string{
		`Mode.On.typed("x");`:           "Mode.typed expects int for parameter 'v', got string",
		`m.nope();`:                     "Mode has no method nope",
		`m.label(1);`:                   "Mode.label expects string for parameter 's', got int",
		`Mode.On.label(s: 2);`:          "Mode.label expects string for parameter 's', got int",
		`m.typed();`:                    "no matching overload for Mode.typed",
		`m.variant();`:                  "Mode.variant is a field, not a method",
		`edonor.Shade.Dark.tint(1);`:    "edonor.Shade.tint expects string for parameter 's', got int",
		`edonor.Shade.Dark.typed("x");`: "edonor.Shade.typed expects int for parameter 'v', got string",
		`Shade.Dark.zap();`:             "Shade has no method zap",
	}
	for call, want := range cases {
		_, diags := Source(file, prelude+call+"\n", classCheckOpts(dir))
		found := false
		for _, d := range diags {
			if d.Severity == SeverityError && strings.Contains(d.Message, want) {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s: want %q, got %v", call, want, diags)
		}
	}
}
