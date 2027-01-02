package semantic_test

import (
	"strings"
	"testing"
)

func TestTypeMember_UnknownReceiverMayHaveTheField(t *testing.T) {
	// Arrange
	input := `import io;
class Event { string type = "x"; }
any v = Event();
io.println(v.type.toString());
io.println(Event.type.toString());
`

	// Act
	got := strings.Join(methodCheckMessages(t, input), "\n")

	// Assert
	if got != "5:23: Type has no method toString" {
		t.Fatalf("diagnostics: %s", got)
	}
}

func TestTypeMember_VariablesAreNotTakenForTypes(t *testing.T) {
	// Arrange
	input := `import io;
class event { string type = "x"; }
class Wrap { event event = event(); }
func early(): string { return later.type.upper(); }
func same(event event): string { return event.type.upper(); }
let later = event();
io.println(Wrap().event.type.upper());
`

	// Act
	got := strings.Join(methodCheckMessages(t, input), "\n")

	// Assert
	if got != "" {
		t.Fatalf("diagnostics: %s", got)
	}
}

func TestTypeMember_ValuesWithoutFieldsAreStillChecked(t *testing.T) {
	// Arrange
	input := `enum Color { Red }
Color c = Color.Red;
int|string u = 1;
let f = (int x) => x;
func number(): int { return 1; }
c.type.a();
Color.Red.type.b();
u.type.c();
f.type.d();
number().type.e();
"${u}".type.f();
null.type.g();
Color.type.h();
`
	want := "6:8: Type has no method a\n7:16: Type has no method b\n8:8: Type has no method c\n9:8: Type has no method d\n10:15: Type has no method e\n11:13: Type has no method f\n12:11: Type has no method g\n13:12: Type has no method h"

	// Act
	got := strings.Join(methodCheckMessages(t, input), "\n")

	// Assert
	if got != want {
		t.Fatalf("diagnostics:\n%s\nwant:\n%s", got, want)
	}
}
