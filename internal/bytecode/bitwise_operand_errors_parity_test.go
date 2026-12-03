package bytecode_test

import (
	"strings"
	"testing"
)

const bitwiseOperandErrors = `import io;
func t(string label, func f): void {
    try { f(); io.println("${label}: ok"); } catch (TypeError e) { io.println("${label}: ${typeof(e)} ${e.message}"); }
}
class Ops {
    any v = 2.5;
    func shift(): any { return this.v << 1; }
}
any f = 2.0f; any i = 1; any d = 2.0;
t("f&i", func(): any { return f & i; });
t("i|f", func(): any { return i | f; });
t("f^f", func(): any { return f ^ f; });
t("f<<i", func(): any { return f << i; });
t("i>>f", func(): any { return i >> f; });
t("d&i", func(): any { return d & i; });
t("d&f", func(): any { return d & f; });
t("f&d", func(): any { return f & d; });
t("i<<d", func(): any { return i << d; });
t("f&=", func(): any { any x = 2.0f; x &= 1; return x; });
t("d|=", func(): any { any x = 2.0; x |= 1; return x; });
t("method", func(): any { return Ops().shift(); });
t("typed", func(): any { float x = 2.0f; return x | 1; });
`

func TestBitwiseOperandErrorsParity(t *testing.T) {
	ev, vm := parityOutputs(t, bitwiseOperandErrors)
	if ev != vm {
		t.Fatalf("bitwise operand errors diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	for _, want := range []string{
		"f&i: TypeError unsupported operands for &: float and int",
		"d&f: TypeError unsupported operands for &: decimal and float",
		"i<<d: TypeError unsupported operands for <<: int and decimal",
		"f&=: TypeError unsupported operands for &: float and int",
		"d|=: TypeError unsupported operands for |: decimal and int",
		"method: TypeError unsupported operands for <<: decimal and int",
		"typed: TypeError unsupported operands for |: float and int",
	} {
		if !strings.Contains(vm, want+"\n") {
			t.Fatalf("missing %q in:\n%s", want, vm)
		}
	}
}
