package check

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCheck_OverloadedFunctionWrongArgumentInTypedContext_ReportedOnce(t *testing.T) {
	base := "func over(string s): string { return s; }\nfunc over(bool b): string { return \"b\"; }\n"
	cases := []struct {
		line string
		want string
	}{
		{"func r(): string { return over(1); }", "3:27: error[semantic]: no matching overload for over: got (int), expected (string) or (bool)"},
		{"func d(): void { string s = over(1); }", "3:29: error[semantic]: no matching overload for over: got (int), expected (string) or (bool)"},
		{"func r(): string {\n    return over(1);\n}", "4:12: error[semantic]: no matching overload for over: got (int), expected (string) or (bool)"},
	}
	dir := t.TempDir()
	for _, tc := range cases {
		// Act
		_, diags := Source(filepath.Join(dir, "main.gb"), base+tc.line+"\n", classCheckOpts(dir))

		// Assert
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
