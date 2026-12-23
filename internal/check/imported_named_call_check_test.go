package check

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const importedNamedDonor = `module named_call_donor;
export class Box {
    int size;
    func Box(int size, string tag = "t") { this.size = size; }
    func Box(string label) { this.size = 1; }
}
export class Pair<T> {
    T left;
    func Pair(T left, T right) { this.left = left; }
}
export class Sub extends Box {}
export func make(int x, string label = "a"): string { return "${label}${x}"; }
export func make(bool flag): string { return "flag"; }
export func scale(float factor, Box box): string { return "s"; }
export func total(string label, int... values): string { return label; }
export func first<T>(list<T> items, T fallback): T { return fallback; }
export func maybe(?string name = null, int|string key = 0): string { return "m"; }
export func renamed(any next): any { return func(int count): int { return next(count); }; }
@renamed
export func wrapped(int n): int { return n; }
`

const importedNamedHeader = `import io;
import named_call_donor;
import named_call_donor as d;
from named_call_donor import make, Box, Pair, Sub, total, first, maybe, wrapped;
any iv = 1;
class Local { static func tally(string label, int... values): string { return label; } }
`

func importedNamedCheck(t *testing.T, body string) []Diagnostic {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "named_call_donor.gb"), []byte(importedNamedDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), importedNamedHeader+body, classCheckOpts(dir))
	return diags
}

func errorMessages(diags []Diagnostic) []string {
	var got []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			got = append(got, fmt.Sprintf("%s @%d:%d", d.Message, d.Line, d.Column))
		}
	}
	return got
}

func TestCheckAcceptsNamedCallsToImportedFunctionsAndConstructors(t *testing.T) {
	diags := importedNamedCheck(t, `
io.println(named_call_donor.make(x: 1));
io.println(d.make(label: "b", x: 2));
io.println(make(3, label: "c"));
io.println(d.make(flag: true));
io.println(d.make(x: iv));
io.println(make(flag: iv));
Box b = named_call_donor.Box(size: 2);
Box c = d.Box(tag: "k", size: iv);
Box e = Box(label: "abc");
Pair<int> p = Pair<int>(right: 2, left: 1);
Pair<string> q = d.Pair<string>(left: "x", right: "y");
io.println(d.scale(box: b, factor: 2));
io.println(total(label: "n"));
io.println(d.total("m", values: 3));
io.println(first(fallback: 7, items: [1]));
io.println(maybe(key: "k", name: null));
io.println(d.maybe(key: 3));
io.println(wrapped(count: 4));
io.println(Local.tally(label: "a", values: 2));
Sub s = Sub();
`)
	if got := errorMessages(diags); len(got) > 0 {
		t.Fatalf("named calls an imported signature accepts must not be rejected: %q", got)
	}
}

func TestCheckRejectsNamedCallsNoImportedOverloadAccepts(t *testing.T) {
	diags := importedNamedCheck(t, `
io.println(named_call_donor.make(y: 1));
io.println(d.make(x: "s"));
io.println(make(1, labl: "b"));
io.println(make(x: 1, x: 2));
io.println(d.make(label: "z"));
io.println(make(flag: iv, x: 1));
Box b = named_call_donor.Box(sise: 2);
Box c = Box(size: "x");
Box e = d.Box(label: 3);
io.println(d.scale(box: b, factor: "f"));
io.println(total(label: 1));
io.println(d.maybe(name: 3));
io.println(d.maybe(nam: "n"));
io.println(Local.tally(label: 1));
Sub s = Sub(bogus: 1);
`)
	want := []string{
		"no matching overload for named_call_donor.make: got (y: int) @8:29",
		"no matching overload for d.make: got (x: string) @9:14",
		"no matching overload for make: got (int, labl: string) @10:12",
		"no matching overload for make: got (x: int, x: int) @11:12",
		"no matching overload for d.make: got (label: string) @12:14",
		"no matching overload for make: got (flag: any, x: int) @13:12",
		"no matching overload for named_call_donor.Box: got (sise: int) @14:26",
		"no matching overload for Box: got (size: string) @15:9",
		"no matching overload for d.Box: got (label: int) @16:11",
		"d.scale expects float for parameter 'factor', got string @17:14",
		"total expects string for parameter 'label', got int @18:12",
		"d.maybe expects ?string for parameter 'name', got int @19:14",
		"no matching overload for d.maybe: got (nam: string) @20:14",
		"Local.tally expects string for parameter 'label', got int @21:18",
		"no matching overload for Sub: got (bogus: int) @22:9",
	}
	if got := errorMessages(diags); !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestCheckRejectsNamedCallsToLocalFunctionsAndConstructors(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"make(y: 1);":           "no matching overload for make",
		"make(x: \"s\");":       "make expects int for parameter 'x', got string",
		"make(1, labl: \"b\");": "no matching overload for make",
		"Box(sise: 2);":         "no matching overload for Box",
		"Box(size: \"x\");":     "Box expects int for parameter 'size', got string",
	}
	for call, want := range cases {
		src := "func make(int x, string label = \"a\"): string { return label; }\n" +
			"class Box { int size; func Box(int size, string tag = \"t\") { this.size = size; } }\n" + call + "\n"
		_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))
		if got := errorMessages(diags); len(got) != 1 || got[0] != want+" @3:1" {
			t.Errorf("%s: got %q, want %q", call, got, want)
		}
	}
}
