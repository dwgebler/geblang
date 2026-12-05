package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckValidatesMethodsOnQualifiedReceivers(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "basemod.gb", `module basemod;
export class Base {
    func greet(string who): string { return who; }
}
`)
	writeModule(t, dir, "shop.gb", `module shop;
import basemod;
export class Cart extends basemod.Base {
    func add(int qty): int { return qty; }
}
export class Item {
    func price(): int { return 1; }
}
`)
	main := `import shop;
import shop as s;
from shop import Cart as Basket;
class Item {
    func local(): int { return 1; }
}
shop.Cart a = shop.Cart();
a.add(1);
a.greet("x");
a.missing();
a.add(1, 2);
a.add("x");
a.greet(1);
s.Cart b = s.Cart();
b.add(1);
b.nope();
Basket c = Basket();
c.add(2);
c.gone();
c.greet(true);
shop.Item d = shop.Item();
d.price();
d.local();
Item e = Item();
e.local();
`
	_, diags := Source(filepath.Join(dir, "main.gb"), main, classCheckOpts(dir))
	var got []string
	for _, d := range diags {
		got = append(got, d.String())
	}
	joined := strings.Join(got, "\n")
	for _, want := range []string{
		"10:3: error[semantic]: shop.Cart has no method missing",
		"11:3: error[semantic]: no matching overload for shop.Cart.add",
		"12:3: error[semantic]: shop.Cart.add expects int for parameter 'qty', got string",
		"13:3: error[semantic]: shop.Cart.greet expects string for parameter 'who', got int",
		"16:3: error[semantic]: s.Cart has no method nope",
		"19:3: error[semantic]: Basket has no method gone",
		"20:3: error[semantic]: Basket.greet expects string for parameter 'who', got bool",
		"23:3: error[semantic]: shop.Item has no method local",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in diagnostics:\n%s", want, joined)
		}
	}
	if len(got) != 8 {
		t.Fatalf("expected 8 diagnostics, got %d:\n%s", len(got), joined)
	}
}

func TestCheckJudgesImportedFieldTypesInTheirOwnModule(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "meters.gb", `module meters;
export type MaybeNum = ?int;
export class Meter {
    MaybeNum reading = null;
    int count = 0;
    func set(MaybeNum v): void { this.reading = v; }
}
`)
	main := `import meters;
import meters as m;
from meters import Meter;
class Gauge extends Meter {}
Gauge g = Gauge();
g.reading = null;
g.set(null);
m.Meter h = m.Meter();
h.reading = null;
h.count = "x";
`
	_, diags := Source(filepath.Join(dir, "main.gb"), main, classCheckOpts(dir))
	var got []string
	for _, d := range diags {
		got = append(got, d.String())
	}
	joined := strings.Join(got, "\n")
	if len(got) != 1 || !strings.Contains(joined, "10:3: error[semantic]: cannot assign string to int field m.Meter.count") {
		t.Fatalf("expected only the count field mismatch, got:\n%s", joined)
	}
}
