package semantic_test

import (
	"strings"
	"testing"

	"geblang/internal/semantic"
)

const boolConditionPrelude = `class Flag {
    func __not(): bool { return false; }
}
func maybe(): ?bool { return null; }
let n = 0;
let s = "x";
any dyn = 1;
?int nint = null;
list<int> xs = [1];
bool ok = true;
int | bool u = true;
`

func conditionDiagnostics(diags []semantic.Diagnostic) []semantic.Diagnostic {
	var out []semantic.Diagnostic
	for _, d := range diags {
		if strings.Contains(d.Message, "must be bool") || strings.Contains(d.Message, "expects bool") {
			out = append(out, d)
		}
	}
	return out
}

func TestAnalyzer_NonBoolConditionInAlwaysEvaluatedPosition_IsError(t *testing.T) {
	cases := map[string]string{
		"if":                   "if (n) { }",
		"else if":              "if (ok) { } else if (s) { }",
		"while":                "while (xs) { break; }",
		"for condition":        "for (let i = 0; i; i += 1) { }",
		"ternary":              "let t = n ? 1 : 2;",
		"not":                  "let b = !n;",
		"and left":             "let b = n && ok;",
		"or left":              "let b = s || ok;",
		"assert":               "assert(n);",
		"comprehension filter": "let ys = [x for x in xs if n];",
		"null literal":         "if (null) { }",
		"inside function":      "func f(int v): void { if (v) { } }",
		"inside method":        "class C { func m(string v): bool { return v ? true : false; } }",
	}
	for name, body := range cases {
		diags := conditionDiagnostics(analyzeInput(t, boolConditionPrelude+body+"\n"))

		if len(diags) != 1 || diags[0].Severity != semantic.SeverityError {
			t.Errorf("%s: got %v, want one error", name, diags)
		}
	}
}

func TestAnalyzer_NonBoolRightOperandOfShortCircuit_IsWarning(t *testing.T) {
	for _, body := range []string{"let b = ok && n;", "let b = ok || s;", "let b = ok && nint;"} {
		diags := conditionDiagnostics(analyzeInput(t, boolConditionPrelude+body+"\n"))

		if len(diags) != 1 || diags[0].Severity != semantic.SeverityWarning {
			t.Errorf("%q: got %v, want one warning", body, diags)
		}
	}
}

func TestAnalyzer_ConditionThatMayBeBool_IsNotReported(t *testing.T) {
	for _, body := range []string{
		"if (ok) { }",
		"if (dyn) { }",
		"if (u) { }",
		"if (maybe() ?? false) { }",
		"let b = !Flag();",
		"let b = !ok;",
		"assert(ok);",
		"let ys = [x for x in xs if x > 0];",
		"let ys = [x for x in xs if x];",
		"func assert(int v): void { }\nassert(1);",
	} {
		diags := conditionDiagnostics(analyzeInput(t, boolConditionPrelude+body+"\n"))

		if len(diags) != 0 {
			t.Errorf("%q: unexpected %v", body, diags)
		}
	}
}
