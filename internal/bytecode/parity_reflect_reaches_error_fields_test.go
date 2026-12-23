package bytecode_test

import "testing"

func TestParityReflectReaches_WalksBuiltInErrorFields(t *testing.T) {
	// Arrange
	source := `import io;
import json;
import reflect;
class Required { string name; int age; }
class AppError extends Error { list<int> data = []; }
let target = [7];
try {
    json.parseAs("{}", Required);
} catch (MissingFieldError e) {
    let names = e.fields;
    io.println(reflect.reaches(e, names));
    io.println(reflect.reaches([{"e": e}], names));
    io.println(reflect.reaches(e, "age"));
    io.println(reflect.reaches(e, ["name", "age"]));
}
try {
    json.parse("{bad");
} catch (ParseError e) {
    io.println(reflect.reaches(e, e.line));
}
try {
    let thrown = AppError("x");
    thrown.data = target;
    throw thrown;
} catch (AppError e) {
    io.println(reflect.reaches(e, target));
}
io.println(reflect.reaches(ValueError("v"), target));
`
	want := "true\ntrue\ntrue\nfalse\ntrue\ntrue\nfalse\n"

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm   %q\nwant %q", eval, vm, want)
	}
}
