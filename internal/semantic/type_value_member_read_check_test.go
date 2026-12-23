package semantic_test

import (
	"strings"
	"testing"
)

func TestMemberReadsOnTypeValues_AreErrors(t *testing.T) {
	// Arrange
	input := `import io;
import reflect;
class Foo {}
let t = typeof(2);
io.println(typeof(1).name);
io.println(t.kind);
io.println(reflect.typeOf(1).name);
io.println(Foo.type.name);
io.println(typeof(1).type.label);
typeof(1).name.upper();
`
	want := []string{
		"5:22: Type has no member name",
		"6:14: Type has no member kind",
		"7:30: Type has no member name",
		"8:21: Type has no member name",
		"9:27: Type has no member label",
		"10:11: Type has no member name",
	}

	// Act
	got := methodCheckMessages(t, input)

	// Assert
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestTypeMemberAndUncertainReceivers_AreNotMemberReadErrors(t *testing.T) {
	// Arrange
	input := `import io;
class Type {
    string label = "own";
}
func f<T>(): any { return T.nosuch; }
any held = int;
io.println(typeof(1).type);
io.println(held.name);
io.println(typeof(1)?.name);
io.println(Type().label);
io.println(string.compare("a", "b"));
io.println(f<int>());
`

	// Act
	got := methodCheckMessages(t, input)

	// Assert
	if len(got) != 0 {
		t.Fatalf("unexpected diagnostics: %v", got)
	}
}

func TestUnknownStaticReadOnBuiltinTypeName_IsError(t *testing.T) {
	// Arrange
	input := `import io;
io.println(int.nosuch);
io.println(list.size);
let f = decimal.parse;
io.println(int.type);
any i = int;
io.println(i.nosuch);
io.println("${f}");
`
	want := []string{
		"2:16: int has no exported member nosuch",
		"3:17: list has no exported member size",
		"4:17: decimal has no exported member parse",
	}

	// Act
	got := methodCheckMessages(t, input)

	// Assert
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
