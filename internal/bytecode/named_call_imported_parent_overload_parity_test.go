package bytecode_test

import (
	"strings"
	"testing"
)

func TestNamedCallBelowAnImportedParent_ChoosesTheOverloadAPositionalCallWould(t *testing.T) {
	const parents = `export class P { func k(int a): string { return "int"; } static func s(int a, int b = 2): string { return "int"; } }
export class Q extends P {}
export class F { func k(float a): string { return "parent"; } static func s(float a): string { return "parent"; } }
`
	const children = `class C extends PREFIXQ { func k(float a): string { return "float"; } static func s(float a, float c = 1.0f): string { return "float"; } }
class D extends C {}
class U extends D { func named(int n): string { return parent.k(a: n); } func spread(int n): string { return parent.k(...{"a": n}); } func literal(): string { return parent.k(a: 1); } func positional(): string { return parent.k(1); } }
class T extends PREFIXF { func k(float a, int b = 2): string { return "b"; } func k(float a, float c = 1.0f): string { return "c"; } static func s(float a, int b = 2): string { return "b"; } static func s(float a, float c = 1.0f): string { return "c"; } }
class R extends PREFIXP { func k(int z): string { return "renamed"; } }
int n = 1; any v = 1; C c = C(); D d = D(); any y = c; T t = T();
`
	settings := map[string]struct {
		files map[string]string
		head  string
	}{
		"imported": {map[string]string{"upper.gb": "module upper;\n" + parents}, "import upper;\n" + strings.ReplaceAll(children, "PREFIX", "upper.")},
		"local":    {nil, strings.ReplaceAll(parents, "export ", "") + strings.ReplaceAll(children, "PREFIX", "")},
	}
	for call, want := range map[string]string{
		`c.k(a: n)`:          "int",
		`c.k(a: v)`:          "int",
		`c.k(a: 1)`:          "int",
		`c.k(a: 1.0f)`:       "float",
		`c?.k(a: n)`:         "int",
		`y.k(a: n)`:          "int",
		`d.k(a: n)`:          "int",
		`c.k(...{"a": n})`:   "int",
		`(c.k)(a: n)`:        "int",
		`U().named(1)`:       "int",
		`U().spread(1)`:      "int",
		`U().positional()`:   "int",
		`U().literal()`:      "int",
		`C.s(a: n)`:          "int",
		`C.s(a: 1)`:          "int",
		`C.s(1)`:             "int",
		`C.s(a: 1, b: 3)`:    "int",
		`C.s(a: 1, c: 2.0f)`: "float",
		`D.s(...{"a": n})`:   "int",
		`(C.s)(a: n)`:        "int",
		`t.k(a: n)`:          "ambiguous overload for T.k",
		`t.k(a: n, b: 3)`:    "b",
		`T.s(a: n)`:          "ambiguous overload for T.s",
		`R().k(z: 1)`:        "renamed",
		`R().k(a: 1)`:        "refused",
	} {
		for name, setting := range settings {
			t.Run(name+" "+call, func(t *testing.T) {
				source := "import io;\n" + setting.head + "any r = null;\ntry { r = " + call + "; } catch (Error e) { r = e.message.contains(\"no matching\") || e.message.contains(\"unknown\") ? \"refused\" : e.message; }\nio.println(r);\n"

				ev, vm := parityModuleOutputs(t, setting.files, source)

				if ev != want+"\n" || vm != want+"\n" {
					t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
				}
			})
		}
	}
}
