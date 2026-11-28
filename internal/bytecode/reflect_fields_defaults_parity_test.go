package bytecode_test

import (
	"strings"
	"testing"
)

func TestParityReflectFieldsDefaultsAndBuiltinShape(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import reflect;
import http;
func seed(): int { return 1; }
class User {
    int id = 0;
    int computed = seed();
    ?string name;
}
io.println("${reflect.fields(User)}");
io.println("${reflect.fields(http.Request)[0]}");
`)
	if ev != vm {
		t.Fatalf("reflect.fields diverges:\nevaluator: %q\nvm: %q", ev, vm)
	}
	for _, want := range []string{`"hasDefault": true, "name": "computed"`, `"hasDefault": true, "name": "id"`, `"hasDefault": false, "name": "name"`, `"decorators": []`} {
		if !strings.Contains(vm, want) {
			t.Fatalf("missing %s in %q", want, vm)
		}
	}
}
