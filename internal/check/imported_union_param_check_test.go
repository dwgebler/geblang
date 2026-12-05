package check

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const importedUnionDonor = `module union_param_donor;
export type Key = int | string;
type Hidden = int | string;
export class Item {}
export func maybe(?string name = null, int|string key = 0): string { return "m"; }
export func pick(Key k): string { return "p"; }
export func hidden(Hidden k): string { return "h"; }
export func optional(?int | string k): string { return "o"; }
export func optionalAlias(?Key k): string { return "a"; }
export func ratio(float | string r): string { return "r"; }
export func either(Item | int v): string { return "e"; }
export class Slot {
    func Slot(int | string id) {}
    func put(int | string k): string { return "put"; }
    func keyed(Key k): string { return "keyed"; }
}
`

const importedUnionHeader = `import io;
import union_param_donor;
import union_param_donor as u;
from union_param_donor import maybe, pick, Slot, Item;
any loose = true;
Slot slot = Slot(1);
`

func importedUnionCheck(t *testing.T, body string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "union_param_donor.gb"), []byte(importedUnionDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), importedUnionHeader+body, classCheckOpts(dir))
	return errorMessages(diags)
}

func TestCheckAcceptsImportedUnionParameterArguments(t *testing.T) {
	got := importedUnionCheck(t, `
io.println(union_param_donor.maybe(null, 1));
io.println(u.maybe("n", "k"));
io.println(maybe(key: "k"));
io.println(maybe(null, loose));
io.println(u.pick(1));
io.println(pick(k: "s"));
io.println(u.hidden(2));
io.println(u.optional(null));
io.println(u.optional("x"));
io.println(u.optionalAlias(null));
io.println(u.ratio(1));
io.println(u.ratio(1.5f));
io.println(u.either(Item()));
Slot s = u.Slot("id");
io.println(slot.put(3));
io.println(slot.put(k: "k"));
io.println(slot.keyed(loose));
`)
	if len(got) > 0 {
		t.Fatalf("arguments a union parameter accepts must not be rejected: %q", got)
	}
}

func TestCheckRejectsImportedUnionParameterMismatches(t *testing.T) {
	got := importedUnionCheck(t, `
io.println(union_param_donor.maybe(null, true));
io.println(u.maybe(key: true));
io.println(maybe(null, 1.5));
io.println(u.pick(true));
io.println(pick(k: [1]));
io.println(u.hidden(false));
io.println(u.optional(true));
io.println(u.optionalAlias(2.5));
io.println(u.ratio(true));
Slot s = u.Slot(true);
Slot t = Slot(id: false);
io.println(slot.put(true));
io.println(slot.put(k: 1.5));
io.println(slot.keyed(false));
io.println(u.ratio(2.5));
io.println(u.either(true));
`)
	want := []string{
		"union_param_donor.maybe expects int | string for parameter 'key', got bool @8:30",
		"u.maybe expects int | string for parameter 'key', got bool @9:14",
		"maybe expects int | string for parameter 'key', got decimal @10:12",
		"u.pick expects int | string for parameter 'k', got bool @11:14",
		"pick expects int | string for parameter 'k', got list<int> @12:12",
		"u.hidden expects int | string for parameter 'k', got bool @13:14",
		"u.optional expects ?int | string for parameter 'k', got bool @14:14",
		"u.optionalAlias expects ?int | ?string for parameter 'k', got decimal @15:14",
		"u.ratio expects float | string for parameter 'r', got bool @16:14",
		"u.Slot expects int | string for parameter 'id', got bool @17:12",
		"Slot expects int | string for parameter 'id', got bool @18:10",
		"Slot.put expects int | string for parameter 'k', got bool @19:17",
		"Slot.put expects int | string for parameter 'k', got decimal @20:17",
		"Slot.keyed expects int | string for parameter 'k', got bool @21:17",
		"u.ratio expects float | string for parameter 'r', got decimal @22:14",
		"u.either expects Item | int for parameter 'v', got bool @23:14",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestCheckRejectsLocalMethodUnionParameterMismatches(t *testing.T) {
	dir := t.TempDir()
	src := `type Key = int | string;
class K {
    func m(int | string k): string { return "m"; }
    func n(?Key k): string { return "n"; }
    static func s(float | string k): string { return "s"; }
}
K k = K();
k.m(1);
k.m(k: "x");
k.n(null);
K.s(2);
k.m(true);
k.m(k: 1.5);
k.n(false);
K.s(true);
`
	_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))
	want := []string{
		"K.m expects int | string for parameter 'k', got bool @12:3",
		"K.m expects int | string for parameter 'k', got decimal @13:3",
		"K.n expects ?Key for parameter 'k', got bool @14:3",
		"K.s expects float | string for parameter 'k', got bool @15:3",
	}
	if got := errorMessages(diags); !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}
