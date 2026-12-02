package check

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const namedOverloadDonor = `module named_overload_donor;
export class One {
    static func pick(int x): string { return "int"; }
    static func join(int x, string sep = "-"): string { return "${x}${sep}"; }
    func show(int x): string { return "int"; }
}
@immutable
export class Opaque { static func pick(int x): string { return "int"; } }
`

const namedOverloadClasses = `
import named_overload_donor as donor;
class Local {
    static func pick(int x): string { return "int"; }
    func show(int x): string { return "int"; }
}
class LocalKid extends Local { static func pick(bool flag): string { return "bool"; } }
class OneOne extends donor.One {
    static func pick(bool flag): string { return "bool"; }
    static func join(bool flag): string { return "flag"; }
    func show(bool flag): string { return "bool"; }
}
class Kid extends OneOne {}
class Hidden extends donor.Opaque { static func pick(bool flag): string { return "bool"; } }
any iv = 1;
OneOne inst = OneOne();
`

func namedOverloadCheck(t *testing.T, body string) []Diagnostic {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "named_overload_donor.gb"), []byte(namedOverloadDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "main.gb")
	_, diags := Source(file, namedOverloadClasses+body, classCheckOpts(dir))
	return diags
}

func TestCheckAcceptsNamedCallsToInheritedOverloads(t *testing.T) {
	diags := namedOverloadCheck(t, `
let a = OneOne.pick(x: iv);
let b = OneOne.pick(x: 1);
let c = OneOne.pick(flag: true);
let d = Kid.pick(x: iv);
let e = OneOne.join(x: 1);
let f = OneOne.join(1, sep: "+");
let g = OneOne.join(sep: "+", x: iv);
let h = LocalKid.pick(x: 2);
let i = inst.show(x: iv);
let j = inst.show(flag: false);
let k = Hidden.pick(x: iv);
`)
	if hasError(diags) {
		t.Fatalf("named calls an inherited overload accepts must not be rejected: %v", diags)
	}
}

func TestCheckRejectsNamedCallsNoOverloadAccepts(t *testing.T) {
	diags := namedOverloadCheck(t, `
let a = OneOne.pick(zz: iv);
let b = OneOne.pick(x: 1.5);
let c = Kid.pick(flag: "s");
let d = OneOne.join(sep: "+");
let e = OneOne.join(1, x: 2);
let f = LocalKid.pick(x: "s");
let g = inst.show(x: "s");
let h = inst.show(flag: true, x: 1);
`)
	var got []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			got = append(got, fmt.Sprintf("%s @%d:%d", d.Message, d.Line, d.Column))
		}
	}
	want := []string{
		"no matching overload for OneOne.pick: got (zz: any) @18:16",
		"no matching overload for OneOne.pick: got (x: decimal) @19:16",
		"no matching overload for Kid.pick: got (flag: string) @20:13",
		"no matching overload for OneOne.join: got (sep: string) @21:16",
		"no matching overload for OneOne.join: got (int, x: int) @22:16",
		"no matching overload for LocalKid.pick: got (x: string) @23:18",
		"no matching overload for OneOne.show: got (x: string) @24:14",
		"no matching overload for OneOne.show: got (flag: bool, x: int) @25:14",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}
