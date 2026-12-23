package semantic_test

import (
	"strings"
	"testing"
)

func TestMethodCallsOnTypeSelectorsAndTypeNamesAreErrors(t *testing.T) {
	// Arrange
	input := `import io;
any v = 1;
v.type.toString();
typeof(1).type.name();
int.toString();
list.of(1);
func gen<T>(T x): void {
    T.foo();
}
func shadow(any int): void {
    int.foo();
}
io.println(string.compare("a", "b"));
io.println(int.type);
io.println("${v.type}");
io.println(v?.type);
`
	want := []string{
		"3:8: Type has no method toString",
		"4:16: Type has no method name",
		"5:5: Type has no method toString",
		"6:6: Type has no method of",
	}

	// Act
	got := methodCheckMessages(t, input)

	// Assert
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
