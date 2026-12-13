package semantic_test

import (
	"strings"
	"testing"
)

func TestTypedDictLiteralSpread_AcceptsMatchingSources(t *testing.T) {
	// Arrange
	input := `func build(dict<string, int> d, dict<string, string> s, any loose): void {
    dict<string, int> copy = {...d};
    dict<string, int> more = {...d, "b": 2, ...d};
    dict<string, any> widened = {...d, ...s};
    dict<string, ?int> nullable = {...d};
    dict<string, int | string> mixed = {...d, ...s};
    dict<string, int> opaque = {...loose};
    list<dict<string, int>> nested = [{...d}];
    dict<string, dict<string, int>> deep = {"k": {...d}};
}
`

	// Act
	got := branchDiagnostics(t, input)

	// Assert
	if got != "" {
		t.Fatalf("unexpected diagnostics:\n%s", got)
	}
}

func TestTypedDictLiteralSpread_RejectsMismatchedSources(t *testing.T) {
	// Arrange
	input := `func build(dict<string, int> d, dict<string, string> s, list<int> l): void {
    dict<string, int> strings = {...s};
    dict<string, decimal> widened = {...d};
    dict<string, int> fromList = {...l};
    list<dict<string, int>> nested = [{...s}];
}
`
	want := strings.Join([]string{
		"2:37: cannot spread dict<string, string> into dict<string, int> strings",
		"3:41: cannot spread dict<string, int> into dict<string, decimal> widened",
		"4:38: cannot spread list<int> into dict<string, int> fromList",
		"5:43: cannot spread dict<string, string> into dict<string, int> nested",
	}, "\n")

	// Act
	got := branchDiagnostics(t, input)

	// Assert
	if got != want {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", got, want)
	}
}
