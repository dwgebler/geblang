package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func checkDiagnosticStrings(t *testing.T, dir, src string) []string {
	t.Helper()
	_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))
	var got []string
	for _, d := range diags {
		got = append(got, d.String())
	}
	return got
}

func TestCheckRejectsNamedCallAndUnionValuePartialFits(t *testing.T) {
	base := "type IntOrStr = int | string;\ntype Num = int | float;\nfunc f(int a = 0): ?int { return null; }\nfunc h(int a = 0, int b = 0): int|string { return 1; }\nIntOrStr u = 1;\n"
	cases := []struct {
		src  string
		want []string
	}{
		{"int y = f(a: 1);", []string{"6:9: error[semantic]: cannot assign ?int to int y"}},
		{"int y = 2;\ny = f(a: 1);", []string{"7:5: error[semantic]: cannot assign ?int to int y"}},
		{"int y = h(b: 1);", []string{"6:9: error[semantic]: cannot assign int | string to int y"}},
		{"int y = 2;\ny = h(1, b: 2);", []string{"7:5: error[semantic]: cannot assign int | string to int y"}},
		{"int e = u;", []string{"6:9: error[semantic]: cannot assign int | string to int e"}},
		{"int e = 0;\ne = u;", []string{"7:1: error[semantic]: cannot assign int | string to int e"}},
		{"func g(IntOrStr p): void { int q = p; }", []string{"6:36: error[semantic]: cannot assign int | string to int q"}},
		{"func g(IntOrStr p): void { int q = 0; q = p; }", []string{"6:39: error[semantic]: cannot assign int | string to int q"}},
		{"func g(Num n): void { decimal x = n; }", []string{"6:35: error[semantic]: cannot assign int | float to decimal x"}},
		{"func g(Num n): void { string s = n; }", []string{"6:34: error[semantic]: cannot assign int | float to string s"}},
	}
	dir := t.TempDir()
	for _, tc := range cases {
		got := checkDiagnosticStrings(t, dir, base+tc.src+"\n")
		joined := strings.Join(got, "\n")
		if len(got) != len(tc.want) {
			t.Fatalf("%q: expected %d diagnostic(s), got:\n%s", tc.src, len(tc.want), joined)
		}
		for i, want := range tc.want {
			if !strings.Contains(got[i], want) {
				t.Fatalf("%q: diagnostic %d: expected %q, got:\n%s", tc.src, i, want, joined)
			}
		}
	}
}

func TestCheckAcceptsFittingNamedCallAndUnionValueWrites(t *testing.T) {
	src := `type IntOrStr = int | string;
func f(int a = 0): ?int { return null; }
func h(int a = 0): int|string { return 1; }
func n(int a = 0): int { return 1; }
IntOrStr u = 1;
?int a = f(a: 1);
a = f(a: 2);
IntOrStr b = h(a: 1);
b = h(a: 2);
IntOrStr c = u;
c = u;
int d = n(a: 1);
d = n(a: 2);
any e = u;
let l = f(a: 1);
l = h(a: 1);
let m = u;
m = 5;
string s = "${u}";
func g(IntOrStr p): void {
    if (p instanceof int) {
        int q = p;
    }
}
`
	if got := checkDiagnosticStrings(t, t.TempDir(), src); len(got) != 0 {
		t.Fatalf("expected no diagnostics, got:\n%s", strings.Join(got, "\n"))
	}
}

func TestCheckKeepsImportedNamedCallResultsSilent(t *testing.T) {
	dir := t.TempDir()
	donor := "module named_donor;\nexport func maybe(int a = 0): ?int { return null; }\nexport func either(int a = 0): int|string { return 1; }\n"
	if err := os.WriteFile(filepath.Join(dir, "named_donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import named_donor;
from named_donor import either;
int y = named_donor.maybe(a: 1);
y = named_donor.maybe(a: 2);
int z = either(a: 1);
z = either(a: 2);
`
	if got := checkDiagnosticStrings(t, dir, src); len(got) != 0 {
		t.Fatalf("expected no diagnostics, got:\n%s", strings.Join(got, "\n"))
	}
}
