package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const intWideningDonor = `module widen_donor;

export func half(decimal d): decimal { return d / 2; }

export class Holder<T> {
    T value;
    func Holder(T v) { this.value = v; }
    func give(int i): T { return i; }
}

export class Base {
    func show(int n): string { return "int"; }
    func read(float f): string { return "float ${f}"; }
}
`

const intWideningProgram = `import io;
import widen_donor as donor;

func asDecimal(decimal d): string { return "${typeof(d)} ${d}"; }
func asFloat(float f): string { return "${typeof(f)}"; }
func defaults(float f = 1, int k = 2): string { return "${typeof(f)} ${typeof(k)}"; }
func many(decimal ... ds): string { return "${ds.map((d) => "${typeof(d)}")}"; }
func give(int i): decimal { return i; }
func either(decimal | string v): string { return "${typeof(v)}"; }
func pick(int v): string { return "int"; }
func pick(decimal v): string { return "decimal"; }
func ambiguous(float | decimal v): string { return "${typeof(v)}"; }

class Account {
    decimal balance = 0.0;
    static float rate = 0.0f;
    func Account(decimal opening) { this.balance = opening; }
}

class FloatHolder extends donor.Holder<float> {
    func FloatHolder() { parent(0); }
}

class Local extends donor.Base {
    func show(decimal d): string { return "decimal"; }
    func read(string s): string { return "string"; }
}

func attempt(string label, func body): void {
    try {
        body();
        io.println("${label}: ok");
    } catch (TypeError e) {
        io.println("${label}: ${e.message}");
    }
}

int i = 4;
decimal d = i;
float f = 0.5f;
f = i;
let acct = Account(i);
Account.rate = i;
let p = pick;
io.println(asDecimal(i));
io.println(asFloat(i));
io.println(defaults());
io.println(many(i, 2));
io.println("${typeof(give(i))} ${typeof(d)} ${typeof(f)}");
io.println("${typeof(acct.balance)} ${typeof(Account.rate)}");
io.println("${either(i)} ${pick(i)} ${p(v: i)}");
io.println("${donor.half(i)} ${Local().show(i)} ${Local().read(i)}");
let fh = FloatHolder();
fh.value = i;
io.println("${typeof(donor.Holder<decimal>(i).value)} ${typeof(fh.value)} ${typeof(fh.give(i))}");
any n = i;
any big = 1` + "0000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000" + `;
attempt("ambiguous", func(): void { ambiguous(n); });
attempt("tooLarge", func(): void { asFloat(big); });
list<decimal> ds = [];
attempt("push", func(): void { ds.push(n); });
any ints = [1];
attempt("view", func(): void { list<decimal> v = ints; });
`

func TestIntValuesWidenInScalarSlotsOnBothBackends(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "widen_donor.gb"), []byte(intWideningDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "decimal 4.0\n" +
		"float\n" +
		"float int\n" +
		"[\"decimal\", \"decimal\"]\n" +
		"decimal decimal float\n" +
		"decimal float\n" +
		"decimal int int\n" +
		"2.0 int float 4\n" +
		"decimal float float\n" +
		"ambiguous: ambiguous expects float | decimal for parameter 'v', got int\n" +
		"tooLarge: asFloat expects float for parameter 'f', got int\n" +
		"push: cannot push int to list<decimal>\n" +
		"view: type error: cannot assign list to list<decimal> (element at index 0 is int)\n"

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, intWideningProgram)

	// Assert
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}
