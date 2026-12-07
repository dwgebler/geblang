package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckRejectsPartialCallResultAssignments(t *testing.T) {
	base := "type MaybeInt = ?int;\ntype IntOrStr = int | string;\nfunc f(): ?int { return null; }\nfunc h(): int|string { return 1; }\nfunc fa(): MaybeInt { return f(); }\nfunc ha(): IntOrStr { return 1; }\nfunc d(any a): ?int { return null; }\n"
	cases := []struct {
		src  string
		want []string
	}{
		{"int y = 2;\ny = f();", []string{"9:5: error[semantic]: cannot assign ?int to int y"}},
		{"int y = 2;\ny = h();", []string{"9:5: error[semantic]: cannot assign int | string to int y"}},
		{"int y = 2;\ny = fa();", []string{"9:5: error[semantic]: cannot assign ?int to int y"}},
		{"int y = 2;\ny = ha();", []string{"9:5: error[semantic]: cannot assign int | string to int y"}},
		{"string y = \"\";\ny = h();", []string{"9:5: error[semantic]: cannot assign int | string to string y"}},
		{"func g(any a): void { int y = 2; y = d(a); }", []string{"8:38: error[semantic]: cannot assign ?int to int y"}},
		{"func g(?int p): void { int y = 2; y = p; }", []string{"8:35: error[semantic]: cannot assign ?int to int y"}},
		{"func g(any a): void { int y = d(a); }", []string{"8:31: error[semantic]: cannot assign ?int to int y"}},
		{"int y = 2;\ny = f();\ny = h();", []string{"9:5: error[semantic]: cannot assign ?int to int y", "10:5: error[semantic]: cannot assign int | string to int y"}},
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

func TestCheckAcceptsFullyFittingCallResultAssignments(t *testing.T) {
	src := "type IntOrStr = int | string;\nfunc f(): ?int { return null; }\nfunc h(): int|string { return 1; }\nfunc n(): int { return 1; }\n?int a = 1;\na = f();\nIntOrStr b = 1;\nb = h();\nint c = 0;\nc = n();\n?int e = n();\nlet l = 1;\nl = f();\n"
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
