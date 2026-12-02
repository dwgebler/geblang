package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckReportsImportedGenericInterfaceArguments(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "donor.gb", `module donor;
export class Item {}
export interface Holder<T> { func get(): T; }
export interface Titled<A> extends Holder<A> {}
export class IntH implements Holder<int> { func get(): int { return 1; } }
export class ItemH implements Holder<Item> { func get(): Item { return Item(); } }
export class TitledInt implements Titled<int> { func get(): int { return 2; } }
export class Raw<T> implements Holder<T> { func get(): T { return null; } }
export class SubInt extends IntH {}
`)
	main := `import donor;
from donor import Holder, IntH, Titled, Item;
import donor as dd;
interface Local<B> extends donor.Holder<B> {}
class LocalInt implements donor.Holder<int> { func get(): int { return 1; } }
class LocalT implements Local<int> { func get(): int { return 1; } }
class FromT implements Titled<int> { func get(): int { return 1; } }
class Sub2 extends donor.SubInt {}
type HS = donor.Holder<string>;
func takes(donor.Holder<string> h): int { return 1; }
func gives(): Holder<string> { return LocalT(); }
donor.Holder<string> bad1 = donor.IntH();
Holder<string> bad2 = IntH();
dd.Holder<string> bad3 = dd.IntH();
donor.Holder<string> bad4 = LocalInt();
donor.Holder<string> bad5 = LocalT();
Holder<string> bad6 = FromT();
HS bad7 = donor.TitledInt();
Holder<string> bad8 = Sub2();
Holder<string> bad9 = donor.Raw<int>();
Holder<int> bad10 = donor.ItemH();
let n = takes(LocalInt());
Holder<int> ok1 = IntH();
donor.Holder<int> ok2 = LocalT();
dd.Holder<int> ok3 = donor.TitledInt();
Holder<int> ok4 = Sub2();
Holder<string> ok5 = donor.Raw();
Holder<Item> ok6 = donor.ItemH();
donor.Holder<donor.Item> ok7 = dd.ItemH();
Holder<string> ok8 = donor.Raw<string>();
`
	_, diags := Source(filepath.Join(dir, "main.gb"), main, classCheckOpts(dir))
	var got []string
	for _, d := range diags {
		got = append(got, d.String())
	}
	joined := strings.Join(got, "\n")
	for _, want := range []string{
		"11:39: error[semantic]: cannot return LocalT from gives returning Holder<string>",
		"12:29: error[semantic]: cannot assign donor.IntH to donor.Holder<string> bad1",
		"13:23: error[semantic]: cannot assign IntH to Holder<string> bad2",
		"14:26: error[semantic]: cannot assign dd.IntH to dd.Holder<string> bad3",
		"15:29: error[semantic]: cannot assign LocalInt to donor.Holder<string> bad4",
		"16:29: error[semantic]: cannot assign LocalT to donor.Holder<string> bad5",
		"17:23: error[semantic]: cannot assign FromT to Holder<string> bad6",
		"18:11: error[semantic]: cannot assign donor.TitledInt to HS bad7",
		"19:23: error[semantic]: cannot assign Sub2 to Holder<string> bad8",
		"20:23: error[semantic]: cannot assign donor.Raw<int> to Holder<string> bad9",
		"21:21: error[semantic]: cannot assign donor.ItemH to Holder<int> bad10",
		"22:9: error[semantic]: no matching overload for takes: got (LocalInt), expected (donor.Holder<string>)",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in diagnostics:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, " ok") {
		t.Fatalf("unexpected diagnostic on a matching binding:\n%s", joined)
	}
	if len(got) != 12 {
		t.Fatalf("expected 12 diagnostics, got %d:\n%s", len(got), joined)
	}
}

func TestCheckAcceptsImportedClassesForInterfaceAndCallableTargets(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "shapes.gb", `module shapes;
export interface Shape { func area(): int; }
export class Square implements Shape { func area(): int { return 4; } }
export class Runner { func __invoke(): int { return 1; } }
export class Base {}
export class Derived extends Base {}
export interface Holder<T> { func get(): T; }
export interface Titled<A> extends Holder<A> {}
export type TextHolder = Holder<string>;
`)
	main := `import shapes;
from shapes import Square, Runner;
shapes.Shape s = shapes.Square();
shapes.Shape t = Square();
callable r = Runner();
shapes.Base b = shapes.Derived();
any a = shapes.Square();
interface Labelled<B> extends shapes.Titled<B> {}
class Local implements Labelled<string> { func get(): string { return "s"; } }
func make(): shapes.TextHolder { return Local(); }
`
	_, diags := Source(filepath.Join(dir, "main.gb"), main, classCheckOpts(dir))
	for _, d := range diags {
		if d.Severity == SeverityError {
			t.Fatalf("unexpected diagnostic: %s", d.String())
		}
	}
}

func TestCheckRejectsImportedClassWithoutInvokeAsCallable(t *testing.T) {
	dir := t.TempDir()
	writeModule(t, dir, "shapes.gb", `module shapes;
export class Square { func area(): int { return 4; } }
export class Runner { func __invoke(): int { return 1; } }
`)
	main := `import shapes;
callable ok = shapes.Runner();
callable bad = shapes.Square();
`
	_, diags := Source(filepath.Join(dir, "main.gb"), main, classCheckOpts(dir))
	var errs []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			errs = append(errs, d.String())
		}
	}
	if len(errs) != 1 || !strings.Contains(errs[0], "3:16: error[semantic]: cannot assign shapes.Square to callable bad") {
		t.Fatalf("expected one diagnostic for the non-invokable class, got:\n%s", strings.Join(errs, "\n"))
	}
}
