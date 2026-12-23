package semantic_test

import (
	"fmt"
	"strings"
	"testing"
)

func methodCheckMessages(t *testing.T, input string) []string {
	t.Helper()
	var got []string
	for _, d := range analyzeWithMethodChecks(t, input) {
		got = append(got, fmt.Sprintf("%d:%d: %s", d.Line, d.Column, d.Message))
	}
	return got
}

func TestMethodCallsOnTypeValuesAreErrors(t *testing.T) {
	// Arrange
	input := `import io;
import reflect;
let t = typeof(2);
typeof(1).toString();
typeof(1).toInt();
t.upper();
reflect.typeOf(1).toBool();
io.println("${t}");
io.println(t == int);
io.println(t as string);
`
	want := []string{
		"4:11: Type has no method toString",
		"5:11: Type has no method toInt",
		"6:3: Type has no method upper",
		"7:19: Type has no method toBool",
	}

	// Act
	got := methodCheckMessages(t, input)

	// Assert
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestMethodCallsOnAUserClassNamedTypeAreNotTypeValueErrors(t *testing.T) {
	// Arrange
	input := `class Type {
    func toString(): string { return "own"; }
}
Type().toString();
`

	// Act
	got := methodCheckMessages(t, input)

	// Assert
	if len(got) != 0 {
		t.Fatalf("unexpected diagnostics: %v", got)
	}
}
