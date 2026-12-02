package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckReportsReturnTypedOverloadMismatchOnce(t *testing.T) {
	base := "class Box {}\nfunc mk(): Box { return Box(); }\nfunc mk(int a): Box { return Box(); }\nfunc takesInt(int x): int { return x; }\n"
	cases := []struct {
		line string
		want string
	}{
		{"int w = mk();", "5:9: error[semantic]: no matching overload for mk returning int"},
		{"int t = mk(1);", "5:9: error[semantic]: no matching overload for mk returning int"},
		{"int x = (mk());", "5:10: error[semantic]: no matching overload for mk returning int"},
		{"func back(): int { return mk(); }", "5:27: error[semantic]: no matching overload for mk returning int"},
		{"func back(): ?string { return mk(); }", "5:31: error[semantic]: no matching overload for mk returning ?string"},
		{"func local(): void { int z = mk(); }", "5:30: error[semantic]: no matching overload for mk returning int"},
		{"class H { int slot = mk(); }", "5:15: error[semantic]: cannot assign Box to int field H.slot"},
		{"takesInt(mk());", "5:10: error[type]: takesInt expects int for parameter 'x', got Box"},
		{"int u = 0;\nu = mk();", "6:1: error[type]: no matching overload for mk"},
		{"int q = takesInt(\"s\");", "5:9: error[semantic]: no matching overload for takesInt: got (string), expected (int)"},
		{"func r(): int { return takesInt(\"s\"); }", "5:24: error[semantic]: no matching overload for takesInt: got (string), expected (int)"},
		{"Box b = mk(\"s\");", "5:9: error[semantic]: no matching overload for mk: got (string), expected () or (int)"},
		{"func r(): string { return takesInt(1); }", "5:27: error[semantic]: no matching overload for takesInt returning string"},
	}
	dir := t.TempDir()
	for _, tc := range cases {
		_, diags := Source(filepath.Join(dir, "main.gb"), base+tc.line+"\n", classCheckOpts(dir))
		var got []string
		for _, d := range diags {
			got = append(got, d.String())
		}
		joined := strings.Join(got, "\n")
		if len(got) != 1 || !strings.Contains(joined, tc.want) {
			t.Fatalf("%s: expected only %q, got:\n%s", tc.line, tc.want, joined)
		}
	}
}
