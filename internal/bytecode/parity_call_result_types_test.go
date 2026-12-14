package bytecode_test

import "testing"

func TestParityCallResultMismatches_HiddenBehindAny_ThrowTheSameTypeError(t *testing.T) {
	// Arrange
	source := `import io;
import json;
import re;
import reflect;
func takesInt(int n): int { return n; }
func hide(any v): any { return v; }
class Base { string name = "a"; func label(): string { return "s"; } }
class Child extends Base {}
func attempt(func(): void body): string {
    try {
        body();
    } catch (TypeError e) {
        return e.message;
    }
    return "no error";
}
Child c = Child();
io.println(attempt(func(): void { takesInt(hide(json.stringify(1))); }));
io.println(attempt(func(): void { int n = hide(io.print("")); }));
io.println(attempt(func(): void { string s = hide(re.compile("a")); }));
io.println(attempt(func(): void { takesInt(hide(c.label())); }));
io.println(reflect.setField(c, "name", "b") == c);
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "takesInt expects int for parameter 'n', got string\ntype error: cannot assign null to int\ntype error: cannot assign Pattern to string\ntakesInt expects int for parameter 'n', got string\ntrue\n"
	if ev != want {
		t.Fatalf("got:\n%s\nwant:\n%s", ev, want)
	}
}
