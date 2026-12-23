package bytecode_test

import (
	"strings"
	"testing"
)

func TestNestedFunctionReassignment_RejectedBeforeEitherBackend(t *testing.T) {
	cases := map[string]string{
		"function_body":   "func outer(): void { func f(): int { return 1; } f = func(): int { return 2; }; }\n",
		"dead_branch":     "func outer(): void { func f(): int { return 1; } if (false) { f = func(): int { return 2; }; } }\n",
		"loop_after_call": "func outer(): void { func f(int n): int { return n; } for (int i in range(2)) { f(i); f = func(int n): int { return n; }; } }\n",
		"top_level_block": "if (true) { func f(): int { return 1; } f = func(): int { return 2; }; }\n",
		"sibling_closure": "func outer(): void { func f(): int { return 1; } func g(): void { f = func(): int { return 3; }; } }\n",
		"method_body":     "class C { func m(): void { func f(): int { return 1; } f = func(): int { return 2; }; } }\n",
		"overloaded":      "func outer(): void { func f(int a): int { return a; } func f(string a): int { return 0; } f = func(int a): int { return a; }; }\n",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			// Act
			errs := constAnalyzerErrors(t, source)

			// Assert
			if len(errs) != 1 || errs[0] != `cannot assign to constant "f"` {
				t.Fatalf("want one const error, got %v", errs)
			}
		})
	}
}

func TestNestedFunctionShadows_StayAssignableOnBothBackends(t *testing.T) {
	// Arrange
	source := `import io;
func outer(): string {
    func f(): int { return 1; }
    let h = func(): int { return 5; };
    h = func(): int { return 6; };
    string inner = "";
    if (true) {
        let f = func(): int { return 9; };
        f = func(): int { return 10; };
        inner = "${f()}";
    }
    return "${h()} ${inner} ${f()}";
}
io.println(outer());
`
	if errs := constAnalyzerErrors(t, source); len(errs) != 0 {
		t.Fatalf("shadowing flagged: %v", errs)
	}

	// Act
	ev, vm := parityOutputs(t, source)

	// Assert
	if ev != vm || strings.TrimSpace(ev) != "6 10 1" {
		t.Fatalf("evaluator=%q vm=%q", ev, vm)
	}
}
