package semantic_test

import (
	"strings"
	"testing"
)

func TestAnalyzerRejectsIntegerLiteralsTooLargeForFloat(t *testing.T) {
	huge := "1" + strings.Repeat("0", 330)
	prelude := "func direct(float x): float { return x; }\nclass C { func C(float v) {} }\n"
	cases := map[string]string{
		"declaration":       "float a = " + huge + ";",
		"assignment":        "float a = 1.0f;\na = " + huge + ";",
		"negated literal":   "float a = -" + huge + ";",
		"ternary branch":    "bool flag = true;\nfloat a = flag ? 1 : " + huge + ";",
		"function argument": "direct(" + huge + ");",
		"constructor":       "C(" + huge + ");",
		"return":            "func r(): float { return " + huge + "; }",
	}
	for name, body := range cases {
		diags := analyzeInput(t, prelude+body+"\n")
		found := 0
		for _, d := range diags {
			if strings.Contains(d.Message, "is too large for float") {
				found++
			}
		}
		if found != 1 {
			t.Errorf("%s: %d oversized-literal diagnostics, want 1 (%v)", name, found, diags)
		}
	}
}

func TestAnalyzerAcceptsLargeLiteralsThatFitOrAreNotFloat(t *testing.T) {
	huge := "1" + strings.Repeat("0", 330)
	for _, src := range []string{
		"float a = 9007199254740993;\n",
		"float a = 1" + strings.Repeat("0", 300) + ";\n",
		"decimal d = " + huge + ";\n",
		"int i = " + huge + ";\n",
	} {
		for _, d := range analyzeInput(t, src) {
			if strings.Contains(d.Message, "too large for float") {
				t.Errorf("%q: unexpected %s", src, d.Message)
			}
		}
	}
}
