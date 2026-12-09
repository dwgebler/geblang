package check

import (
	"strings"
	"testing"
)

func TestCheckTernaryBranchesUseTheConditionsNarrowing(t *testing.T) {
	cases := map[string]string{
		"declaration":       "func f(?string x): string {\n    string b = (x != null) ? x : \"d\";\n    return b;\n}\n",
		"and condition":     "func f(?string x): string {\n    string b = (x != null && !x.isEmpty()) ? x : \"d\";\n    return b;\n}\n",
		"return":            "func f(?string x): string {\n    return (x != null) ? x : \"d\";\n}\n",
		"reassignment":      "func f(?string x): string {\n    string b = \"s\";\n    b = (x != null) ? x : \"d\";\n    return b;\n}\n",
		"field write":       "class Box { string s = \"\"; }\nfunc f(?string x): string {\n    Box box = Box();\n    box.s = (x != null) ? x : \"d\";\n    return box.s;\n}\n",
		"false branch":      "func f(?string x): string {\n    return (x == null) ? \"d\" : x;\n}\n",
		"or condition":      "func f(?string x): string {\n    return (x == null || x.isEmpty()) ? \"d\" : x;\n}\n",
		"nested":            "func f(?string x, ?string y): string {\n    return (x != null) ? ((y != null) ? y : x) : \"d\";\n}\n",
		"instanceof":        "func f(any v): string {\n    string s = (v instanceof string) ? v : \"no\";\n    return s;\n}\n",
		"yield":             "func f(?string x): Generator<string> {\n    yield (x != null) ? x : \"d\";\n}\n",
		"coalesce fallback": "func f(?string x, ?string y): string {\n    return (x != null) ? x : (y ?? \"d\");\n}\n",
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

func TestCheckTernaryBranchesStillRejectUnnarrowedValues(t *testing.T) {
	cases := map[string]string{
		"null branch":         "func f(?string x): string {\n    string b = (x == null) ? x : \"d\";\n    return b;\n}\n",
		"other variable":      "func f(?string x, ?string y): string {\n    return (y != null) ? x : \"d\";\n}\n",
		"or condition":        "func f(?string x, ?string y): string {\n    return (x != null || y != null) ? x : \"d\";\n}\n",
		"nested wrong branch": "func f(?string x, ?string y): string {\n    return (x != null) ? ((y != null) ? x : y) : \"d\";\n}\n",
		"reassignment":        "func f(?string x): string {\n    string b = \"s\";\n    b = (x == null) ? x : \"d\";\n    return b;\n}\n",
		"field write":         "class Box { string s = \"\"; }\nfunc f(?string x): string {\n    Box box = Box();\n    box.s = (x == null) ? x : \"d\";\n    return box.s;\n}\n",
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
