package semantic_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestFunctionArgumentsTheCompilerCannotTypeAreChecked(t *testing.T) {
	// Arrange
	input := `func take(string s): string { return s; }
func takeAny(any s): string { return "a"; }
func takeBase(Base b): string { return "b"; }
func helper(): void {}
class Base { int n = 1; any loose = 2; static string label = "x"; }
class Sub extends Base {}
class Named {
    func Named(string s) {}
}
enum E { A }
Base b = Sub();
take(typeof(1));
take(E.A);
take(Base);
take(helper);
Named(typeof(1));
take(Base.label);
take("${typeof(1)}");
takeAny(typeof(1));
takeAny(E.A);
takeBase(Sub());
takeBase(b);
takeBase(b.loose);
func outer(): void {
    take(typeof(2));
}
`
	want := []string{
		"12:6: take expects string for parameter 's', got Type",
		"13:6: take expects string for parameter 's', got E",
		"14:6: take expects string for parameter 's', got class",
		"15:6: take expects string for parameter 's', got func(): void",
		"16:7: Named expects string for parameter 's', got Type",
		"25:10: take expects string for parameter 's', got Type",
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
