package semantic_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestNestedFunctionCallArgumentsAreChecked(t *testing.T) {
	// Arrange
	input := `func outer(): void {
    func take(string s): string { return s; }
    func two(int a, int b = 2): int { return a + b; }
    func over(int a): int { return a; }
    func over(string a): string { return a; }
    func first(): int { return later("x"); }
    func later(int n): int { return n; }
    take(1);
    two();
    two(1, 2, 3);
    two(1, c: 3);
    take(typeof(1));
    over(1.5f);
    take("ok");
    two(1, b: 3);
    over("ok");
    over(1);
    first();
    let cb = func(): string { return take(2); };
    if (true) {
        int take = 5;
        take.abs();
    }
}
`
	want := []string{
		"6:32: later expects int for parameter 'n', got string",
		"8:5: take expects string for parameter 's', got int",
		"9:5: no matching overload for two: got ()",
		"10:5: no matching overload for two: got (int, int, int)",
		"11:5: no matching overload for two: got (int, c: int)",
		"12:5: take expects string for parameter 's', got Type",
		"13:5: no matching overload for over: got (float)",
		"19:38: take expects string for parameter 's', got int",
	}

	// Act
	var got []string
	for _, d := range analyzeInput(t, input) {
		got = append(got, fmt.Sprintf("%d:%d: %s", d.Line, d.Column, d.Message))
	}

	// Assert
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestDecoratedNestedFunctionCallsAreNotChecked(t *testing.T) {
	// Arrange
	input := `func wrap(func fn): func { return func(any ...xs): any { return null; }; }
func outer(): void {
    @wrap
    func take(string s): string { return s; }
    take(1, 2);
}
`

	// Act
	diagnostics := analyzeInput(t, input)

	// Assert
	if len(diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diagnostics)
	}
}
