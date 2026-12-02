package bytecode_test

import "testing"

func TestParityInstanceofIterableMatchesParameter(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
class Bag {
    func __iter(): any { return [1, 2]; }
}
class Ticks {
    int n = 0;
    func __next(): any { this.n = this.n + 1; return this.n; }
    func __done(): bool { return this.n >= 2; }
}
class SubTicks extends Ticks {}
class Plain {}
func gen(): generator<int> { yield 1; }
func accepts(iterable xs): string { return "ok"; }
func kind(any v): string {
    return match (v) {
        case iterable it => "it";
        default => "no";
    };
}
func bound<T>(any v): bool { return v instanceof T; }
let values = [[1], {1}, {"a": 1}, "s", 1..3, gen(), Bag(), SubTicks(), Plain(), 1, null, func(): int { return 1; }];
for (v in values) {
    string p = "";
    try { p = accepts(v); } catch (Error e) { p = "no"; }
    string c = "";
    try { c = "${typeof(v as iterable)}"; } catch (Error e) { c = "err"; }
    io.println("${v instanceof iterable} ${p} ${kind(v)} ${bound<iterable>(v)} ${c}");
}
io.println([1, 2] instanceof iterable<int>);
io.println(["a"] instanceof iterable<int>);
io.println(null instanceof ?iterable);
`)
	want := "true ok it true list\n" +
		"true ok it true set\n" +
		"true ok it true dict\n" +
		"true ok it true string\n" +
		"true ok it true range\n" +
		"true ok it true generator\n" +
		"true ok it true Bag\n" +
		"true ok it true SubTicks\n" +
		"false no no false err\n" +
		"false no no false err\n" +
		"false no no false err\n" +
		"false no no false err\n" +
		"true\nfalse\ntrue\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestParityInstanceofIterableCrossModule(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"iti_donor.gb": `module iti_donor;
export class Pages {
    func __iter(): any { return [1, 2]; }
}
export func isIterable(any v): bool { return v instanceof iterable; }
`})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import iti_donor;
class Local extends iti_donor.Pages {}
class Plain {}
io.println(iti_donor.Pages() instanceof iterable);
io.println(Local() instanceof iterable);
io.println(iti_donor.isIterable(Local()));
io.println(iti_donor.isIterable(Plain()));
`)
	want := "true\ntrue\ntrue\nfalse\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
