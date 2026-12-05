package check

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const importedStaticBase = `module static_call_base;
export class Root {
    static func root(string label): string { return label; }
}
`

const importedStaticDonor = `module static_call_donor;
import static_call_base as base;
export type Key = int | string;
func loose(any f): any { return f; }
export class C {
    static int count = 0;
    static any handler = null;
    static func one(string label): string { return label; }
    static func pair(int a, int b): int { return a + b; }
    static func pair(string a): int { return 1; }
    static func keyed(Key k): string { return "k"; }
    @loose
    static func wrapped(string label): string { return label; }
    func inst(int n): int { return n; }
}
export class D extends C {}
export class R extends base.Root {}
export class Magic {
    static func __callStatic(string name, list<any> args): any { return name; }
    static func one(string label): string { return label; }
}
@loose
export class Tagged {
    static func one(string label): string { return label; }
}
export class Box<T> {
    static func of(T value): string { return "b"; }
}
export class Orphan extends Missing {
    static func one(string label): string { return label; }
}
export enum Color { Red, Green }
`

const importedStaticHeader = `import io;
import static_call_donor;
import static_call_donor as s;
from static_call_donor import C, D, R, Magic, Tagged, Box, Orphan, Color;
any loose = 1;
class E extends C {}
`

func importedStaticCheck(t *testing.T, body string) []string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range map[string]string{"static_call_donor.gb": importedStaticDonor, "static_call_base.gb": importedStaticBase} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), importedStaticHeader+body, classCheckOpts(dir))
	return errorMessages(diags)
}

func TestCheckAcceptsStaticCallsOnImportedClasses(t *testing.T) {
	got := importedStaticCheck(t, `
io.println(C.one("a"));
io.println(static_call_donor.C.one(label: "b"));
io.println(s.C.pair(1, 2));
io.println(s.C.pair("x"));
io.println(D.pair(a: 1, b: 2));
io.println(s.D.one(loose));
io.println(E.one("e"));
io.println(R.root("r"));
io.println(s.R.root(label: "r"));
io.println(C.keyed(1));
io.println(C.wrapped(1));
io.println(C.inst(1));
io.println(C.handler(1));
io.println(Magic.one(1));
io.println(Magic.anything(1));
io.println(Tagged.one(1));
io.println(Box.of(1));
io.println(Orphan.one(1));
io.println(Color.Red);
func shadow(any s): void { s.C.one(1); }
`)
	if len(got) > 0 {
		t.Fatalf("static calls an imported class accepts must not be rejected: %q", got)
	}
}

func TestCheckRejectsStaticCallsNoImportedOverloadAccepts(t *testing.T) {
	got := importedStaticCheck(t, `
io.println(C.one(1));
io.println(static_call_donor.C.one(1));
io.println(s.C.one(label: 1));
io.println(s.C.pair(true));
io.println(D.one(1));
io.println(s.D.pair(a: "x", b: 2));
io.println(E.one(1));
io.println(R.root(1));
io.println(s.R.root(label: 2));
io.println(C.keyed(true));
io.println(C.one());
io.println(s.C.nope(1));
`)
	want := []string{
		"C.one expects string for parameter 'label', got int @8:14",
		"static_call_donor.C.one expects string for parameter 'label', got int @9:32",
		"s.C.one expects string for parameter 'label', got int @10:16",
		"no matching overload for s.C.pair: got (bool) @11:16",
		"D.one expects string for parameter 'label', got int @12:14",
		"no matching overload for s.D.pair: got (a: string, b: int) @13:16",
		"E.one expects string for parameter 'label', got int @14:14",
		"R.root expects string for parameter 'label', got int @15:14",
		"s.R.root expects string for parameter 'label', got int @16:16",
		"C.keyed expects int | string for parameter 'k', got bool @17:14",
		"no matching overload for C.one: got () @18:14",
		"s.C has no method nope @19:16",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}
