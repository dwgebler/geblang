package semantic_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestWrongArgumentInTypedContextIsReportedOnce(t *testing.T) {
	// Arrange
	input := `class C {
    int n = 1;
    func ri(): int { return 1; }
}
func take(string s): string { return s; }
func over(string s): string { return s; }
func over(bool b): string { return "b"; }
func ret(C c): string {
    return take(typeof(c));
}
func decl(C c): void {
    string s = take(typeof(1));
}
func gen(C c): generator<string> {
    yield take(C);
}
func overRet(C c): string {
    return over(typeof(1));
}
func literal(): string {
    return take(1);
}
`
	want := []string{
		"9:17: take expects string for parameter 's', got Type",
		"12:21: take expects string for parameter 's', got Type",
		"15:16: take expects string for parameter 's', got class",
		"18:12: no matching overload for over: got (Type)",
		"21:12: no matching overload for take: got (int), expected (string)",
	}

	// Act
	var got []string
	for _, d := range analyzeWithMethodChecks(t, input) {
		got = append(got, fmt.Sprintf("%d:%d: %s", d.Line, d.Column, d.Message))
	}

	// Assert
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
