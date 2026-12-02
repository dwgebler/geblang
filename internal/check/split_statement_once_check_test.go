package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckReportsSplitStatementMismatchOnce(t *testing.T) {
	base := "class Box {}\nfunc mk(): Box { return Box(); }\nfunc mk(int a): Box { return Box(); }\nfunc takesInt(int x): int { return x; }\n"
	cases := []struct {
		src  string
		want []string
	}{
		{"int w =\n    mk();", []string{"6:5: error[semantic]: no matching overload for mk returning int"}},
		{"int t =\n    mk(1);", []string{"6:5: error[semantic]: no matching overload for mk returning int"}},
		{"int x = (\n    mk());", []string{"6:5: error[semantic]: no matching overload for mk returning int"}},
		{"func back(): int {\n    return\n        mk();\n}", []string{"7:9: error[semantic]: no matching overload for mk returning int"}},
		{"func back(): ?string {\n    return mk(\n    );\n}", []string{"6:12: error[semantic]: no matching overload for mk returning ?string"}},
		{"func local(): void {\n    int z =\n        mk();\n}", []string{"7:9: error[semantic]: no matching overload for mk returning int"}},
		{"class H {\n    int slot =\n        mk();\n}", []string{"6:9: error[semantic]: cannot assign Box to int field H.slot"}},
		{"class H {\n    static int slot =\n        mk();\n}", []string{"6:16: error[semantic]: cannot assign Box to int field H.slot"}},
		{"class H { static int s = 0; }\nH.s =\n    mk();", []string{"6:3: error[semantic]: cannot assign Box to int field H.s"}},
		{"takesInt(\n    mk());", []string{"error[type]: takesInt expects int for parameter 'x', got Box"}},
		{"int u = 0;\nu =\n    mk();", []string{"error[type]: no matching overload for mk"}},
		{"int q =\n    takesInt(\"s\");", []string{"6:5: error[semantic]: no matching overload for takesInt: got (string), expected (int)"}},
		{"Box b =\n    mk(\"s\");", []string{"6:5: error[semantic]: no matching overload for mk: got (string), expected () or (int)"}},
		{"func r(): string {\n    return\n        takesInt(1);\n}", []string{"7:9: error[semantic]: no matching overload for takesInt returning string"}},
		{"int w = mk(); int t = mk(1);", []string{"5:9: error[semantic]: no matching overload for mk returning int", "5:23: error[semantic]: no matching overload for mk returning int"}},
	}
	dir := t.TempDir()
	for _, tc := range cases {
		_, diags := Source(filepath.Join(dir, "main.gb"), base+tc.src+"\n", classCheckOpts(dir))
		var got []string
		for _, d := range diags {
			got = append(got, d.String())
		}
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

func TestCheckKeepsCompilerErrorFromAnotherStatementOnTheLine(t *testing.T) {
	src := "class Box {\n    func give(): Box { return Box(); }\n}\nfunc mk(): Box { return Box(); }\nclass H { int slot = 0; }\nint u = 0;\nH h = H(); h.slot = Box().give(); u = mk();\n"
	dir := t.TempDir()
	_, diags := Source(filepath.Join(dir, "main.gb"), src, classCheckOpts(dir))
	var got []string
	for _, d := range diags {
		got = append(got, d.String())
	}
	joined := strings.Join(got, "\n")
	for _, want := range []string{"7:14: error[semantic]: cannot assign Box to int field H.slot", "error[type]: no matching overload for mk"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in:\n%s", want, joined)
		}
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 diagnostics, got:\n%s", joined)
	}
}
