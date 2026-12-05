package check

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const untypedResultDonor = `module untyped_donor;
export func loose() { return 11; }
export func typed(int n): int { return n; }
export class Maker {
    func make() { return 3; }
}
`

const untypedResultHeader = `import io;
import untyped_donor;
import untyped_donor as u;
func mystery() { return 5; }
func word() { return "w"; }
func nothing(): void {}
func one(int n): int { return n; }
func named(int n, string s): string { return s; }
func over(int n): string { return "i"; }
func over(string s): string { return "s"; }
func wrap(): int { return mystery(); }
class Holder {
    func raw() { return 7; }
    static func sraw() { return 8; }
    func use(int n): int { return n; }
}
let h = Holder();
let lam = func() { return 9; };
`

func untypedResultCheck(t *testing.T, body string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "untyped_donor.gb"), []byte(untypedResultDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), untypedResultHeader+body, classCheckOpts(dir))
	return errorMessages(diags)
}

func TestCheckAcceptsUntypedFunctionResults(t *testing.T) {
	got := untypedResultCheck(t, `
io.println(one(mystery()));
io.println(one(word()));
io.println(one(one(mystery())));
io.println(named(s: word(), n: mystery()));
io.println(over(mystery()));
int typed = mystery();
string text = mystery();
io.println(one(h.raw()));
io.println(one(Holder.sraw()));
io.println(h.use(h.raw()));
io.println(one(lam()));
io.println(one(untyped_donor.loose()));
io.println(u.typed(u.loose()));
io.println(one(u.Maker().make()));
`)
	if len(got) > 0 {
		t.Fatalf("untyped results are dynamic and must not be rejected: %q", got)
	}
}

func TestCheckStillRejectsVoidResultArguments(t *testing.T) {
	got := untypedResultCheck(t, `
io.println(one(nothing()));
`)
	want := []string{"one expects int for parameter 'n', got void @20:16"}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}
