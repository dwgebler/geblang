package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckAcceptsNullForNullableScalarAliases(t *testing.T) {
	src := `type MaybeInt = ?int;
type Maybe2 = MaybeInt;
type MaybeList = ?list;
type Num = int | decimal;
type MaybeNum = ?Num;
func fa(): MaybeInt { return null; }
func fb(): Maybe2 { return null; }
func fc(): MaybeNum { return null; }
func fd(): MaybeList<int> { return null; }
func fp(MaybeInt p = null): Maybe2 { return p; }
func gen(): generator<Maybe2> { yield null; }
class C {
    MaybeInt f = null;
    Maybe2 g = 1;
    func C() { this.g = null; }
    func m(): Maybe2 { return null; }
    static func s(): MaybeInt { return null; }
}
let lam = func(): Maybe2 { return null; };
MaybeInt d = null;
Maybe2 d2 = null;
d2 = null;
C c = C();
c.f = null;
list<MaybeInt> xs = [1];
xs[0] = null;
`
	dir := t.TempDir()
	_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))
	if len(diags) != 0 {
		var got []string
		for _, d := range diags {
			got = append(got, d.String())
		}
		t.Fatalf("expected no diagnostics, got:\n%s", strings.Join(got, "\n"))
	}
}

func TestCheckAcceptsNullForImportedNullableScalarAliases(t *testing.T) {
	dir := t.TempDir()
	donor := "module alias_donor;\nexport type MaybeInt = ?int;\nexport type Maybe2 = MaybeInt;\n"
	if err := os.WriteFile(filepath.Join(dir, "alias_donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import alias_donor;
from alias_donor import Maybe2;
type Local = alias_donor.MaybeInt;
func fa(): alias_donor.MaybeInt { return null; }
func fb(): Maybe2 { return null; }
func fc(): Local { return null; }
class C {
    Maybe2 g = null;
}
alias_donor.MaybeInt d = null;
d = null;
`
	_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))
	if len(diags) != 0 {
		var got []string
		for _, d := range diags {
			got = append(got, d.String())
		}
		t.Fatalf("expected no diagnostics, got:\n%s", strings.Join(got, "\n"))
	}
}

func TestCheckRejectsNullForNonNullableScalarAliases(t *testing.T) {
	base := "type I = int;\ntype I2 = I;\n"
	cases := []struct {
		src  string
		want string
	}{
		{"func f(): I { return null; }", "3:22: error[semantic]: cannot return null from f returning I"},
		{"func g(): I2 { return null; }", "3:23: error[semantic]: cannot return null from g returning I2"},
		{"I2 d = null;", "3:8: error[semantic]: cannot assign null to I2 d"},
		{"class C {\n    I f = null;\n}", "4:7: error[semantic]: cannot assign null to I field C.f"},
	}
	dir := t.TempDir()
	for _, tc := range cases {
		_, diags := Source(filepath.Join(dir, "main.gb"), base+tc.src+"\n", classCheckOpts(dir))
		var got []string
		for _, d := range diags {
			got = append(got, d.String())
		}
		joined := strings.Join(got, "\n")
		if len(got) != 1 || !strings.Contains(got[0], tc.want) {
			t.Fatalf("%q: expected %q, got:\n%s", tc.src, tc.want, joined)
		}
	}
}
