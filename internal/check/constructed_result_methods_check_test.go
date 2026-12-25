package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const constructedLibrary = `module constructed_lib;
export class Shape { func name(): string { return "shape"; } }
export class Circle extends Shape { func radius(): int { return 1; } }
export class Open { func __call(string name, list<any> args): any { return name; } }
export func make(): Shape { return Shape(); }
export func pick(): Shape { return Circle(); }
export func hidden(func Shape): Shape { return Shape(); }
export func open(): Open { return Open(); }
`

const constructedHeader = `import pathlib;
import web.http as http;
import constructed_lib as lib;
func replace(func f): func { return f; }
class P { func name(): string { return "p"; } }
class S extends P { func own(): int { return 1; } }
@replace class Tagged {}
`

func constructedDiagnostics(t *testing.T, body string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "constructed_lib.gb"), []byte(constructedLibrary), 0o644); err != nil {
		t.Fatal(err)
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), constructedHeader+body, classCheckOpts(dir))
	var out []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			out = append(out, d.Message)
		}
	}
	return out
}

func TestCheckConstructedResult_UnknownMethod_IsAnError(t *testing.T) {
	cases := map[string][2]string{
		"library function":         {"pathlib.of(\"a\").nosuch();", "pathlib.Path has no method nosuch"},
		"library function, alias":  {"http.context({}).nosuch();", "http.Context has no method nosuch"},
		"held library object":      {"let c = http.context({}); c.nosuch();", "http.Context has no method nosuch"},
		"function of this file":    {"func f(): P { return P(); } f().nosuch();", "P has no method nosuch"},
		"subclass's own method":    {"func f(): P { return P(); } f().own();", "P has no method own"},
		"several returns":          {"func f(bool b): P { if (b) { return P(); } return P(); } f(true).nosuch();", "P has no method nosuch"},
		"imported function":        {"lib.make().radius();", "lib.Shape has no method radius"},
		"method of the new object": {"lib.make().name().nosuch();", "string has no method nosuch"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			diags := constructedDiagnostics(t, c[0]+"\n")

			if len(diags) != 1 || !strings.Contains(diags[0], c[1]) {
				t.Fatalf("diagnostics %v, want one containing %q", diags, c[1])
			}
		})
	}
}

func TestCheckConstructedResult_UncertainClass_IsNotReported(t *testing.T) {
	cases := map[string]string{
		"subclass returned":             "func f(): P { return S(); } f().own();",
		"subclass on one path":          "func f(bool b): P { if (b) { return P(); } return S(); } f(false).own();",
		"ternary return":                "func f(bool b): P { return b ? P() : S(); } f(false).own();",
		"variable returned":             "func f(): P { let p = P(); return p; } f().nosuch();",
		"parameter hides the class":     "func f(func P): P { return P(); } f(func(): P { return S(); }).own();",
		"let hides the class":           "func f(): P { let P = func(): P { return S(); }; return P(); } f().own();",
		"loop variable hides the class": "func f(): P { any makers = [S]; for (P in makers) { return P(); } return P(); } f().own();",
		"decorated function":            "@replace func f(): P { return P(); } f().nosuch();",
		"async function":                "async func f(): P { return P(); } f().nosuch();",
		"generic function":              "func f<T>(T x): P { return P(); } f(1).nosuch();",
		"overload returns a subclass":   "func f(int x): P { return P(); } func f(string x): P { return S(); } f(\"a\").own();",
		"decorated class":               "func f(): Tagged { return Tagged(); } f().nosuch();",
		"class with __call":             "lib.open().nosuch();",
		"parent with __call":            "class Sub extends lib.Open {} func f(): Sub { return Sub(); } f().nosuch();",
		"imported subclass":             "lib.pick().radius();",
		"imported hidden class":         "any c = lib.Circle; lib.hidden(c).radius();",
		"reassigned let":                "func f(): P { return P(); } any a = S(); let p = f(); p = a; p.own();",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			diags := constructedDiagnostics(t, body+"\n")

			if len(diags) != 0 {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
		})
	}
}
