package bytecode_test

import (
	"strings"
	"testing"

	"geblang/internal/runtime"
)

func TestBuiltinErrorClassSetParity(t *testing.T) {
	names := runtime.BuiltinErrorClassNames()
	ev, vm := parityOutputs(t, `import io;
import reflect;
for (name in ["`+strings.Join(names, `", "`)+`"]) {
    io.println("${name} ${reflect.isBuiltin(reflect.class(name))}");
}
for (name in ["DatabaseError", "NetworkError", "NotFoundError"]) {
    io.println("${name} ${reflect.class(name)}");
}
`)
	var want strings.Builder
	for _, name := range names {
		want.WriteString(name + " true\n")
	}
	want.WriteString("DatabaseError null\nNetworkError null\nNotFoundError null\n")
	if ev != want.String() || vm != want.String() {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want.String())
	}
}
