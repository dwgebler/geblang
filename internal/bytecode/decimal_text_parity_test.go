package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const decimalTextDecls = `
class Line {
    decimal price = 0;
}
class Priced {
    decimal amount;
    func Priced(decimal amount) {
        this.amount = amount;
    }
}
class Ledger {
    decimal total = 0;
    list<decimal> parts = [];
    ?decimal tax = null;
    dict<string, list<decimal>> deep = {};
    Line line = Line();
    Priced priced = Priced(0);
}
func sample(): Ledger {
    let l = Ledger();
    l.total = 12345678901234567890.123456789;
    l.parts = [1.10, 2.5];
    l.tax = 0.1;
    l.deep = {"x": [0.3, 0.7]};
    l.line.price = 4.05;
    l.priced = Priced(7.5);
    return l;
}
func show(Ledger l): void {
    io.println("${l.total} ${l.parts} ${l.tax} ${l.deep} ${l.line.price} ${l.priced.amount} ${typeof(l.parts[0])} ${l.deep["x"][0] + l.deep["x"][1] == 1.0}");
}
`

func TestParityDecimalTextRoundTrips(t *testing.T) {
	source := "import io;\nimport yaml;\nimport toml;\nimport json;\n" + decimalTextDecls + `
show(yaml.parseAs(yaml.stringify(sample()), Ledger));
show(toml.parseAs(toml.stringify(sample()), Ledger));
let j = json.parseAs("{\"total\": \"0.30\", \"parts\": [\"1e2\"]}", Ledger);
io.println("${j.total} ${j.parts} ${typeof(j.total)}");
try {
    yaml.parseAs("total: \"1/3\"\n", Ledger);
} catch (TypeError e) {
    io.println(e.message);
}
`
	line := "12345678901234567890.123456789 [1.1, 2.5] 0.1 {\"x\": [0.3, 0.7]} 4.05 7.5 decimal true\n"
	want := line + line +
		"0.3 [100.0] decimal\n" +
		"cannot assign string to decimal field Ledger.total\n"
	ev, vm := parityOutputsStdlib(t, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityDecimalTextAcrossModules(t *testing.T) {
	dir := t.TempDir()
	module := "module decdonor;\nimport yaml;\n" + `
export class Price {
    decimal amount = 0;
    dict<string, decimal> byKey = {};
}
export func parse(string text, any target): any {
    return yaml.parseAs(text, target);
}
`
	if err := os.WriteFile(filepath.Join(dir, "decdonor.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import yaml;
import decdonor;
class Tagged extends decdonor.Price {
    list<decimal> extra = [];
}
let t = Tagged();
t.amount = 99.95;
t.byKey = {"a": 0.01};
t.extra = [1.5];
let text = yaml.stringify(t);
for (back in [yaml.parseAs(text, Tagged), decdonor.parse(text, Tagged)]) {
    io.println("${back.amount} ${back.byKey} ${back.extra} ${typeof(back.amount)}");
}
`
	line := "99.95 {\"a\": 0.01} [1.5] decimal\n"
	want := line + line
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
