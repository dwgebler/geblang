package semantic_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestOverloadedFunctionArgumentsTheCompilerCannotTypeAreChecked(t *testing.T) {
	// Arrange
	input := `func take(string s): string { return "s"; }
func take(int n): string { return "i"; }
func pair(string s, int n): string { return "a"; }
func pair(int n, string s): string { return "b"; }
func helper(): void {}
class Box { decimal d = 1.5; any loose = 2; string s = "x"; int i = 1; ?string ns = null; func flag(): bool { return true; } func name(): string { return "n"; } }
enum E { A }
Box box = Box();
take(typeof(1));
take(E.A);
take(Box);
take(helper);
pair(typeof(1), 2);
take(box.loose);
take(box.s);
take(box.i);
take(box.ns);
take(box.name());
pair(box.s, 2);
pair(typeof(1), "x");
func outer(): void {
    take(typeof(2));
}
`
	want := []string{
		"9:1: no matching overload for take: got (Type)",
		"10:1: no matching overload for take: got (E)",
		"11:1: no matching overload for take: got (class)",
		"12:1: no matching overload for take: got (func(): void)",
		"13:1: no matching overload for pair: got (Type, int)",
		"20:1: no matching overload for pair: got (Type, string)",
		"22:5: no matching overload for take: got (Type)",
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
