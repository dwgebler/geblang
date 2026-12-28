package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const argumentsLibrary = `module arguments_lib;
export class Box { func size(int extra = 0): int { return extra; } }
export class Wide extends Box { func size(int extra = 0, int more = 0): int { return extra + more; } }
export class Bag<T> { func put(T item): void {} }
export class Open { func __call(string name, list<any> args): any { return name; } func size(int n): int { return n; } }
func replace(func f): func { return f; }
export @replace class Tagged { func size(int n): int { return n; } }
export func make(): Box { return Box(); }
export func wide(): Box { return Wide(); }
export func maybe(): ?Box { return Box(); }
export func open(): Open { return Open(); }
`

const argumentsRelay = `module arguments_relay;
import arguments_lib as inner;
export func boxed(): inner.Box { return inner.Box(); }
`

const argumentsShapes = `module v1.shapes;
export class Box { func size(int extra = 0): int { return extra; } }
`

const argumentsNewShapes = `module v2.shapes;
import v1.shapes as old;
export class Box extends old.Box { func size(int extra = 0, int more = 0): int { return extra + more; } }
`

const argumentsOther = `module arguments_other;
export class Box { func size(string s): string { return s; } }
`

func argumentsDiagnostics(t *testing.T, body string) []string {
	t.Helper()
	dir := t.TempDir()
	for name, source := range map[string]string{"arguments_lib.gb": argumentsLibrary, "arguments_relay.gb": argumentsRelay, "arguments_other.gb": argumentsOther, "v1/shapes.gb": argumentsShapes, "v2/shapes.gb": argumentsNewShapes} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	header := "import arguments_lib as lib;\nimport arguments_relay as relay;\nfrom arguments_lib import Box as Case, Tagged;\n"
	_, diags := Source(filepath.Join(dir, "main.gb"), header+body, classCheckOpts(dir))
	var out []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			out = append(out, d.Message)
		}
	}
	return out
}

func TestCheckConstructedResult_WrongArguments_AreErrors(t *testing.T) {
	const wrongName = "no matching overload for lib.Box.size: got (wrong: int)"
	const wrongType = "lib.Box.size expects int for parameter 'extra', got string"
	cases := map[string][2]string{
		"held, unknown name":       {"let b = lib.make(); b.size(wrong: 1);", wrongName},
		"held, wrong type":         {"let b = lib.make(); b.size(\"text\");", wrongType},
		"const":                    {"const b = lib.make(); b.size(\"text\");", wrongType},
		"direct call":              {"lib.make().size(\"text\");", wrongType},
		"too many arguments":       {"lib.make().size(1, 2);", "no matching overload for lib.Box.size: got (int, int)"},
		"nullable result":          {"let b = lib.maybe(); b.size(\"text\");", wrongType},
		"local function":           {"func f(): lib.Box { return lib.Box(); } let b = f(); b.size(\"text\");", wrongType},
		"local function, method":   {"func f(): lib.Box { return lib.Box(); } let b = f(); b.nosuch();", "lib.Box has no method nosuch"},
		"module also used in body": {"func f(): lib.Box { lib.make(); return lib.Box(); } f().size(\"text\");", wrongType},
		"from-imported class":      {"func f(): Case { return Case(); } f().size(\"text\");", "Case.size expects int for parameter 'extra', got string"},
		"class of this file":       {"class P { func n(int i): int { return i; } } func f(): P { return P(); } let p = f(); p.n(\"a\");", "P.n expects int for parameter 'i', got string"},
		"inside a function":        {"func g(): int { let b = lib.make(); return b.size(\"text\"); }", wrongType},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			diags := argumentsDiagnostics(t, c[0]+"\n")

			if len(diags) != 1 || !strings.Contains(diags[0], c[1]) {
				t.Fatalf("diagnostics %v, want one containing %q", diags, c[1])
			}
		})
	}
}

func TestCheckConstructedResult_ArgumentsThatMayFit_AreNotReported(t *testing.T) {
	cases := map[string]string{
		"valid call":                 "let b = lib.make(); b.size(); b.size(1); b.size(extra: 1);",
		"subclass with more":         "let b = lib.wide(); b.size(1, 2);",
		"local subclass with more":   "func f(): lib.Box { return lib.Wide(); } f().size(1, 2);",
		"subclass on one path":       "func f(bool b): lib.Box { if (b) { return lib.Box(); } return lib.Wide(); } f(false).size(1, 2);",
		"parameter hides the module": "class M { func Box(): lib.Box { return lib.Wide(); } } func f(M lib): lib.Box { return lib.Box(); } f(M()).size(1, 2);",
		"let hides the module":       "class M { func Box(): lib.Box { return lib.Wide(); } } func f(): lib.Box { let lib = M(); return lib.Box(); } f().size(1, 2);",
		"import hides the module":    "import v1.shapes; func f(): shapes.Box { import v2.shapes; return shapes.Box(); } f().size(1, 2);",
		"reassigned let":             "any a = lib.Wide(); let b = lib.make(); b = a; b.size(1, 2);",
		"any argument":               "any a = 1; lib.make().size(a);",
		"decorated class":            "func f(): Tagged { return Tagged(); } f().size(\"a\");",
		"decorated class, qualified": "func f(): lib.Tagged { return lib.Tagged(); } f().size(\"a\");",
		"library spelt as another":   "import arguments_other as inner; let b = relay.boxed(); b.size(1);",
		"generic class":              "func f(): lib.Bag<int> { return lib.Bag<int>(); } f().put(1);",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			diags := argumentsDiagnostics(t, body+"\n")

			if len(diags) != 0 {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
		})
	}
}
