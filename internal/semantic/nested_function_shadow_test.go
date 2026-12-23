package semantic_test

import (
	"strings"
	"testing"

	"geblang/internal/semantic"
)

func TestAnalyzer_NestedFunctionShadowingTopLevel_UsesOwnSignature(t *testing.T) {
	// Arrange
	huge := "1" + strings.Repeat("0", 400)
	prelude := "func b(string s): int { return 1; }\nfunc f(float x): string { return \"top\"; }\nfunc cb(func(int): int fn): int { return fn(1); }\nfunc g(): int { return 1; }\n"
	cases := map[string]string{
		"declared before":   "func o(): int { func b(int n): int { return n; } return b(5); }",
		"declared after":    "func o(): int { func a(): int { return b(6); } func b(int n): int { return n; } return a(); }",
		"other arity":       "func o(): int { func b(int x, int y): int { return x + y; } return b(1, 2); }",
		"return type":       "func o(): string { func b(int n): string { return \"s\"; } string s = b(7); return s; }",
		"return only":       "func o(): string { func g(): string { return \"g\"; } string s = g(); return s; }",
		"ternary argument":  "func o(bool c): int { func b(int n): int { return n; } return b(c ? 4 : 5); }",
		"oversized literal": "func o(): string { func f(int x): string { return \"n\"; } return f(" + huge + "); }",
		"callback hint":     "func o(): int { func cb(func(string): int fn): int { return fn(\"a\"); } return cb((s) => s.length()); }",
		"method body":       "class H { func run(): int { func b(int n): int { return n; } return b(1); } }",
		"nested block":      "func o(): int { if (true) { func b(int n): int { return n; } return b(2); } return 0; }",
	}
	for name, body := range cases {
		// Act
		diags := analyzeInput(t, prelude+body+"\n")

		// Assert
		for _, d := range diags {
			if d.Severity == semantic.SeverityError {
				t.Errorf("%s: unexpected %s", name, d.Message)
			}
		}
	}
}

func TestAnalyzer_NestedFunctionShadow_TopLevelCallsStillChecked(t *testing.T) {
	// Arrange
	source := "func b(string s): int { return 1; }\nfunc o(): int { func b(int n): int { return n; } return b(5); }\nint r = b(5);\n"

	// Act
	diags := analyzeInput(t, source)

	// Assert
	found := 0
	for _, d := range diags {
		if strings.Contains(d.Message, "no matching overload for b") {
			found++
			if d.Line != 3 {
				t.Errorf("overload error on line %d, want 3", d.Line)
			}
		}
	}
	if found != 1 {
		t.Fatalf("%d overload errors, want 1 (%v)", found, diags)
	}
}
