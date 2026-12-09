package check

import (
	"strings"
	"testing"
)

func TestCheckIsNullNarrowsLikeEqualsNull(t *testing.T) {
	cases := map[string]string{
		"if else":        "func f(?string x): string {\n    if (x is null) { return \"d\"; } else { return x; }\n}\n",
		"is not":         "func f(?string x): string {\n    if (x is not null) { return x; }\n    return \"d\";\n}\n",
		"early return":   "func f(?string x): string {\n    if (x is null) { return \"d\"; }\n    return x;\n}\n",
		"null on left":   "func f(?string x): string {\n    if (null is x) { return \"d\"; }\n    return x;\n}\n",
		"ternary":        "func f(?string x): string {\n    return (x is null) ? \"d\" : x;\n}\n",
		"and chain":      "func f(?string x): string {\n    return (x is not null && !x.isEmpty()) ? x : \"d\";\n}\n",
		"or chain guard": "func f(?string x): string {\n    if (x is null || x.isEmpty()) { return \"d\"; }\n    return x;\n}\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			diags := narrowingDiagnostics(t, src)

			if len(diags) != 0 {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
		})
	}
}

func TestCheckIsNullStillRejectsTheNullBranch(t *testing.T) {
	cases := map[string]string{
		"if branch":      "func f(?string x): string {\n    if (x is null) { return x; }\n    return \"d\";\n}\n",
		"ternary branch": "func f(?string x): string {\n    return (x is not null) ? \"d\" : x;\n}\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			diags := narrowingDiagnostics(t, src)

			if len(diags) == 0 || !strings.Contains(strings.Join(diags, "\n"), "?string") {
				t.Fatalf("diagnostics %v, want a ?string mismatch", diags)
			}
		})
	}
}
