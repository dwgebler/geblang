package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const callResultLibrary = `module call_result_lib;
export class Shape {
    func name(): string { return "shape"; }
    static func label(): string { return "l"; }
}
export class Circle extends Shape { func radius(): int { return 1; } }
export class Open { func __call(string name, list<any> args): any { return name; } }
export func names(): list<string> { return ["a"]; }
export func pick(): Shape { return Circle(); }
`

const callResultHeader = `import datetime;
import datetime as dt;
import process;
import json;
import call_result_lib;
import call_result_lib as lib;
from call_result_lib import names, Shape;
func replace(func f): func { return f; }
func local(): list<string> { return ["a"]; }
func maybe(): ?string { return null; }
class Item {
    func title(): string { return "t"; }
    func parts(): list { return [1]; }
    @replace func wrapped(): string { return "w"; }
    async func later(): string { return "l"; }
    func either(int n): int { return n; }
    func either(string s): string { return s; }
}
class Special extends Item { func own(): int { return 1; } }
class Holder<T> {
    T value;
    func Holder(T value) { this.value = value; }
    func get(): T { return this.value; }
    func all(): list<T> { return [this.value]; }
}
let xs = [1, 2];
`

func chainedCallDiagnostics(t *testing.T, body string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "call_result_lib.gb"), []byte(callResultLibrary), 0o644); err != nil {
		t.Fatal(err)
	}
	_, diags := Source(filepath.Join(dir, "main.gb"), callResultHeader+body, classCheckOpts(dir))
	var out []string
	for _, d := range diags {
		if d.Severity == SeverityError {
			out = append(out, d.Message)
		}
	}
	return out
}

func TestCheckCallResult_UnknownMethod_IsAnError(t *testing.T) {
	cases := map[string][2]string{
		"list method with any elements":    {"xs.map((int x) => x).nosuch();", "list has no method nosuch"},
		"dict keys":                        {"{\"a\": 1}.keys().nosuch();", "list has no method nosuch"},
		"never reassigned let":             {"let ys = xs.map((int x) => x); ys.nosuch();", "list has no method nosuch"},
		"let in a function":                {"func f(): void { let ys = local(); ys.nosuch(); }", "list has no method nosuch"},
		"function of this file":            {"local().nosuch();", "list has no method nosuch"},
		"nullable function result":         {"maybe().nosuch();", "string has no method nosuch"},
		"function of an imported module":   {"call_result_lib.names().nosuch();", "list has no method nosuch"},
		"function through an import alias": {"lib.names().nosuch();", "list has no method nosuch"},
		"from-imported function":           {"names().nosuch();", "list has no method nosuch"},
		"method of a new object":           {"Item().title().nosuch();", "string has no method nosuch"},
		"inherited method of a new object": {"Special().parts().nosuch();", "list has no method nosuch"},
		"method of a held new object":      {"let i = Item(); i.title().nosuch();", "string has no method nosuch"},
		"method of a new imported object":  {"Shape().name().nosuch();", "string has no method nosuch"},
		"static method":                    {"lib.Shape.label().nosuch();", "string has no method nosuch"},
		"generic class method":             {"Holder<int>(1).all().nosuch();", "list has no method nosuch"},
		"built-in module function":         {"json.stringify(1).nosuch();", "string has no method nosuch"},
		"native object":                    {"datetime.nowInstant().nosuch();", "datetime.Instant has no method nosuch"},
		"native object through an alias":   {"dt.nowInstant().addDays(1).nosuch();", "datetime.Instant has no method nosuch"},
		"held native object":               {"let d = datetime.nowInstant(); d.nosuch();", "datetime.Instant has no method nosuch"},
		"native object method result":      {"let d = datetime.nowInstant(); d.formatRFC3339().nosuch();", "string has no method nosuch"},
		"argument count":                   {"xs.map((int x) => x).join(\",\", 2, 3);", "list.join does not accept 3 argument(s)"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			diags := chainedCallDiagnostics(t, c[0]+"\n")

			if len(diags) != 1 || !strings.Contains(diags[0], c[1]) {
				t.Fatalf("diagnostics %v, want one containing %q", diags, c[1])
			}
		})
	}
}

func TestCheckCallResult_KnownMethod_IsAccepted(t *testing.T) {
	cases := map[string]string{
		"chained built-ins":    "string s = xs.map((int x) => \"${x}\").join(\",\").upper();",
		"dict keys":            "int n = {\"b\": 1}.keys().sorted().length();",
		"native object":        "int n = datetime.nowInstant().addDays(1).diff(datetime.nowInstant()).inSeconds().abs();",
		"held native object":   "let d = datetime.nowInstant(); bool b = d.isBefore(d.addDays(1));",
		"conversion helper":    "string s = local().toString();",
		"nullable, any method": "maybe().upper();",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			diags := chainedCallDiagnostics(t, body+"\n")

			if len(diags) != 0 {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
		})
	}
}

func TestCheckCallResult_UncertainType_IsNotReported(t *testing.T) {
	cases := map[string]string{
		"any result":                   "func f(): any { return 1; } f().nosuch();",
		"untyped result":               "func f() { return 1; } f().nosuch();",
		"union result":                 "func f(): int|string { return 1; } f().nosuch();",
		"generic function":             "func f<T>(T x): T { return x; } f(1).nosuch();",
		"unbound class parameter":      "Holder(1).get().nosuch();",
		"element of a list":            "xs.first().nosuch();",
		"subclass from a function":     "func f(): Item { return Special(); } f().own();",
		"held subclass":                "func f(): Item { return Special(); } let i = f(); i.own();",
		"imported subclass":            "lib.pick().radius();",
		"typed receiver's override":    "func f(Item i): void { i.title().nosuch(); }",
		"decorated function":           "@replace func f(): string { return \"a\"; } f().nosuch();",
		"decorated method":             "Item().wrapped().nosuch();",
		"async function":               "async func f(): string { return \"a\"; } f().nosuch();",
		"async method":                 "Item().later().nosuch();",
		"generator":                    "func f(): generator<int> { yield 1; } f().nosuch();",
		"overloads that disagree":      "any a = 1; Item().either(a).nosuch();",
		"spread arguments":             "func f(int x): int { return x; } f(...[1]).nosuch();",
		"named arguments":              "func f(int x): int { return x; } f(x: 1).nosuch();",
		"optional call":                "?Item i = Item(); i?.title()?.nosuch();",
		"reassigned let":               "any a = 1; let ys = local(); ys = a; ys.nosuch();",
		"let written by a closure":     "any a = 1; let ys = local(); let w = () => { ys = a; }; w(); ys.nosuch();",
		"class with __call":            "lib.Open().nosuch();",
		"parameter hides a function":   "func f(func local): void { local().nosuch(); }",
		"let hides a function":         "func f(): void { let local = (int x) => x; local(1).nosuch(); }",
		"parameter hides a module":     "func f(any lib): void { lib.names().nosuch(); }",
		"loop variable hides a module": "any things = [1]; for (datetime in things) { datetime.nowInstant().nosuch(); }",
		"nested function hides one":    "func f(): void { func local(): any { return 1; } local().nosuch(); }",
		"partial":                      "func f(int x): int { return x; } f(_).nosuch();",
		"subclass of a native class":   "class R extends process.Result { func own(): int { return 1; } } func f(): process.Result { return R(); } f().own();",
		"callback result":              "func f(func(int): any g): any { return g(1); } f((x) => x).nosuch();",
		"ternary":                      "any a = 1; (true ? a : local()).nosuch();",
		"interface result":             "interface Named { func n(): int; } func f(): Named { return lib.pick() as any; } f().nosuch();",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			diags := chainedCallDiagnostics(t, body+"\n")

			if len(diags) != 0 {
				t.Fatalf("unexpected diagnostics: %v", diags)
			}
		})
	}
}
