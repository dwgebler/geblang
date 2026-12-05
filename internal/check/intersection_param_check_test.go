package check

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const intersectionDonor = `module inter_donor;
export interface Named {
    func name(): string;
}
export interface Aged {
    func age(): int;
}
export type NamedAged = Named & Aged;
export class Person implements Named, Aged {
    func name(): string { return "p"; }
    func age(): int { return 1; }
}
export class OnlyNamed implements Named {
    func name(): string { return "n"; }
}
export func describe(Named & Aged who): string { return who.name(); }
export func describeAlias(NamedAged who): string { return who.name(); }
export func maybe(?NamedAged who): string { return "m"; }
export func plain(Aged who): int { return who.age(); }
export func pair(int n, string s): string { return s; }
export func twice(int n): int { return n; }
export func twice(string s): string { return s; }
export class Greeter {
    func greet(Named & Aged who): string { return who.name(); }
}
export class Pair {
    func Pair(Named & Aged who) {}
}
`

const intersectionHeader = `import io;
import inter_donor;
import inter_donor as d;
from inter_donor import describe, Person, OnlyNamed;
interface Named { func name(): string; }
interface Aged { func age(): int; }
class Both implements Named, Aged {
    func name(): string { return "b"; }
    func age(): int { return 2; }
}
class Child extends Both {}
class Half implements Named {
    func name(): string { return "h"; }
}
class Heir extends d.Person {}
class Shower {
    func show(Named & Aged who): string { return who.name(); }
}
class Holder {
    func Holder(Named & Aged item) {}
}
class Box<T> {
    func put(Named & Aged who): string { return who.name(); }
}
type NA = Named & Aged;
type MaybeNA = ?NA;
func show(Named & Aged who): string { return who.name(); }
func showMaybe(MaybeNA who): string { return "m"; }
func unknown() { return Half(); }
any loose = Half();
NA both = Both();
?Both maybeBoth = Both();
Box<int> box = Box<int>();
d.Greeter greeter = d.Greeter();
`

func intersectionCheck(t *testing.T, body string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "inter_donor.gb"), []byte(intersectionDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), intersectionHeader+body, classCheckOpts(dir))
	return errorMessages(diags)
}

func TestCheckAcceptsIntersectionParameterArguments(t *testing.T) {
	got := intersectionCheck(t, `
io.println(show(Both()));
io.println(show(Child()));
io.println(show(both));
io.println(show(maybeBoth));
io.println(show(loose));
let made = unknown();
io.println(show(made));
io.println(show(who: Child()));
io.println(showMaybe(null));
io.println(Shower().show(Child()));
io.println(Shower().show(who: both));
Holder h = Holder(Child());
io.println(box.put(Child()));
io.println(d.describe(Person()));
io.println(d.describe(Heir()));
io.println(describe(who: Heir()));
io.println(inter_donor.describeAlias(Person()));
io.println(d.maybe(null));
io.println(d.maybe(Heir()));
io.println(d.plain(Heir()));
io.println(d.describe(loose));
io.println(greeter.greet(Heir()));
io.println(greeter.greet(who: Person()));
d.Pair p = d.Pair(Person());
`)
	if len(got) > 0 {
		t.Fatalf("arguments an intersection parameter accepts must not be rejected: %q", got)
	}
}

func TestCheckRejectsIntersectionParameterMismatches(t *testing.T) {
	got := intersectionCheck(t, `
io.println(Shower().show(Half()));
io.println(Shower().show(who: 1));
io.println(box.put(Half()));
io.println(showMaybe(Half()));
io.println(d.describe(OnlyNamed()));
io.println(describe(who: Half()));
io.println(inter_donor.describeAlias(OnlyNamed()));
io.println(d.maybe(OnlyNamed()));
io.println(d.plain(OnlyNamed()));
io.println(d.describe(null));
io.println(greeter.greet(OnlyNamed()));
d.Pair p = d.Pair(who: OnlyNamed());
`)
	want := []string{
		"Shower.show expects Named & Aged for parameter 'who', got Half @36:21",
		"Shower.show expects Named & Aged for parameter 'who', got int @37:21",
		"Box.put expects Named & Aged for parameter 'who', got Half @38:16",
		"d.describe expects d.Named & d.Aged for parameter 'who', got OnlyNamed @40:14",
		"describe expects d.Named & d.Aged for parameter 'who', got Half @41:12",
		"inter_donor.describeAlias expects d.Named & d.Aged for parameter 'who', got OnlyNamed @42:24",
		"d.maybe expects ?d.Named & ?d.Aged for parameter 'who', got OnlyNamed @43:14",
		"d.plain expects d.Aged for parameter 'who', got OnlyNamed @44:14",
		"d.describe expects d.Named & d.Aged for parameter 'who', got null @45:14",
		"d.Greeter.greet expects d.Named & d.Aged for parameter 'who', got OnlyNamed @46:20",
		"d.Pair expects d.Named & d.Aged for parameter 'who', got OnlyNamed @47:14",
		"showMaybe expects ?Named & ?Aged for parameter 'who', got Half @39:22",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestCheckLocalIntersectionCallsReportOnce(t *testing.T) {
	cases := map[string]string{
		"io.println(show(Half()));":        "show expects Named & Aged for parameter 'who', got Half @35:17",
		"Holder h = Holder(item: Half());": "Holder expects Named & Aged for parameter 'item', got Half @35:25",
	}
	for body, want := range cases {
		if got := intersectionCheck(t, body+"\n"); !slices.Equal(got, []string{want}) {
			t.Fatalf("%s: got %q, want %q", body, got, want)
		}
	}
}

func TestCheckImportedSingleSignatureNamesTheParameter(t *testing.T) {
	got := intersectionCheck(t, `
io.println(d.pair(1, 2));
io.println(inter_donor.pair(s: 3, n: 1));
io.println(d.twice(true));
io.println(d.pair(1));
`)
	want := []string{
		"d.pair expects string for parameter 's', got int @36:14",
		"inter_donor.pair expects string for parameter 's', got int @37:24",
		"no matching overload for d.twice: got (bool) @38:14",
		"no matching overload for d.pair: got (int) @39:14",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}
