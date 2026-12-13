package formatter_test

import "testing"

func TestFormat_GroupedTypes_KeepsNeededParentheses(t *testing.T) {
	// Arrange
	src := `func apply((func(int n): int) | string op, ?(int | string)[] items): (func(): void)[] {
    return [];
}

class Hooks {
    (func(string s): bool) | int check = 1;
}

(func(int): int) | string handler = "x";
`

	// Act
	got := roundtrip(t, src)

	// Assert
	parseOK(t, got)
	if got != src {
		t.Fatalf("got:\n%s\nwant:\n%s", got, src)
	}
}

func TestFormat_GroupedTypes_DropsRedundantParentheses(t *testing.T) {
	// Arrange
	src := "func f((int) a, ((int | string) | bool) b, ?(func(int): int) c): void {}\n"

	// Act
	got := roundtrip(t, src)

	// Assert
	if want := "func f(int a, int | string | bool b, ?func(int): int c): void {}\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
