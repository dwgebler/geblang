package bytecode_test

import "testing"

func TestParityLimitErrorClass(t *testing.T) {
	cases := []struct{ name, source, want string }{
		{"built in", `import io;
import errors;
import reflect;
class QuotaError extends LimitError { func QuotaError(string m) { parent(m); } }
for (make in [func(): any { return LimitError("a"); }, func(): any { return QuotaError("b"); }]) {
    try { throw make(); } catch (RuntimeError e) { io.println("${errors.class(e)} ${e.message} ${e instanceof LimitError}"); }
}
io.println(reflect.isBuiltin(reflect.class("LimitError")));
`, "LimitError a true\nQuotaError b true\ntrue\n"},
		{"declared by the program", `import io;
class LimitError extends Error { int limit; func LimitError(string m, int limit) { parent(m); this.limit = limit; } }
try { throw LimitError("mine", 3); } catch (LimitError e) { io.println("${e.message} ${e.limit} ${e instanceof RuntimeError}"); }
`, "mine 3 false\n"},
	}
	for _, c := range cases {
		ev, vm := parityOutputs(t, c.source)

		if ev != c.want || vm != c.want {
			t.Fatalf("%s:\nevaluator: %q\nvm: %q\nwant: %q", c.name, ev, vm, c.want)
		}
	}
}
