package check

import (
	"strings"
	"testing"
)

func TestCheckRejectsCasePatternNamesThatResolveToNothing(t *testing.T) {
	cases := map[string]struct {
		source  string
		message string
	}{
		"bare name":        {"let c = \"x\";\nlet r = match (c) { case Nope => 1; default => 0; };\n", "unknown type or value \"Nope\" in case pattern"},
		"union leaf":       {"let c = \"x\";\nlet r = match (c) { case int | Nope => 1; default => 0; };\n", "unknown type or value \"Nope\" in case pattern"},
		"alternate":        {"let c = \"x\";\nlet r = match (c) { case \"y\" | Nope => 1; default => 0; };\n", "unknown type or value \"Nope\" in case pattern"},
		"dotted head":      {"let c = \"x\";\nlet r = match (c) { case nope.X => 1; default => 0; };\n", "unknown type or value \"nope\" in case pattern"},
		"enum variant":     {"enum Color { Red }\nlet c = Color.Red;\nlet r = match (c) { case Color.Purple => 1; default => 0; };\n", "enum Color has no variant Purple"},
		"match statement":  {"let c = \"x\";\nmatch (c) {\n    case Nope: c = \"y\";\n    default: c = \"z\";\n}\n", "unknown type or value \"Nope\" in case pattern"},
		"in function body": {"func f(string c): int {\n    return match (c) { case Nope => 1; default => 0; };\n}\n", "unknown type or value \"Nope\" in case pattern"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			diags := lintDiagnostics(t, tc.source)

			for _, d := range diags {
				if d.Severity == SeverityError && strings.Contains(d.Message, tc.message) {
					return
				}
			}
			t.Fatalf("expected error %q, got %+v", tc.message, diags)
		})
	}
}

func TestCheckAcceptsCasePatternNamesThatResolve(t *testing.T) {
	cases := map[string]string{
		"constant":        "const string RED = \"red\";\nlet c = \"x\";\nlet r = match (c) { case RED => 1; default => 0; };\n",
		"parameter":       "func f(string c, string want): int {\n    return match (c) { case want => 1; default => 0; };\n}\n",
		"local constant":  "func f(string c): int {\n    const string LOCAL = \"l\";\n    return match (c) { case LOCAL => 1; default => 0; };\n}\n",
		"union of values": "const string A = \"a\";\nconst string B = \"b\";\nlet c = \"x\";\nlet r = match (c) { case A | B => 1; default => 0; };\n",
		"class":           "class Foo {}\nany c = Foo();\nlet r = match (c) { case Foo => 1; default => 0; };\n",
		"enum variant":    "enum Color { Red }\nlet c = Color.Red;\nlet r = match (c) { case Color.Red => 1; default => 0; };\n",
		"static constant": "class V { static const string OK = \"ok\"; }\nlet c = \"x\";\nlet r = match (c) { case V.OK => 1; default => 0; };\n",
		"imported class":  "import shapes;\nany c = shapes.Tag();\nlet r = match (c) { case shapes.Tag => 1; default => 0; };\n",
		"builtin type":    "any c = 1;\nlet r = match (c) { case int | string => 1; default => 0; };\n",
		"scoped import":   "func f(any c): int {\n    import shapes;\n    return match (c) { case shapes.Tag => 1; default => 0; };\n}\n",
		"scoped from":     "func f(any c): int {\n    from shapes import Tag;\n    return match (c) { case Tag => 1; default => 0; };\n}\n",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			diags := lintDiagnostics(t, source)

			for _, d := range diags {
				if d.Severity == SeverityError {
					t.Fatalf("unexpected error: %+v", d)
				}
			}
		})
	}
}
