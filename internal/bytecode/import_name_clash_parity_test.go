package bytecode_test

import (
	"strings"
	"testing"
)

const nameClashUses = `export func f(int a): string { return "int"; }
export func f(REQ r): string { return "own"; }
export func g(REQ r): string { return "own"; }
export func is(any r): string { return "${r instanceof REQ}/${r instanceof OTHER}"; }
export func cast(any r): string { REQ q = r as REQ; return "own"; }
export func casts(any r): string { let q = [r] as list<REQ>; return "own"; }
export func ret(any r): REQ { return r; }
export func items(any r): string { list<REQ> l = [r]; return "own"; }
export class C { ?REQ held = null; list<REQ> many = []; }
`

const nameClashProbe = `func t(string l, callable f): void { try { io.println("${l} ${f()}"); } catch (Error e) { io.println("${l} ${e.class}"); } }
for (v in [own as any, other]) {
    t("f", func(): any { return d.f(v); });
    t("g", func(): any { return d.g(v); });
    t("is", func(): any { return d.is(v); });
    t("cast", func(): any { return d.cast(v); });
    t("casts", func(): any { return d.casts(v); });
    t("ret", func(): any { d.ret(v); return "own"; });
    t("items", func(): any { return d.items(v); });
    t("field", func(): any { let c = d.C(); c.held = v; return "own"; });
    t("list field", func(): any { let c = d.C(); c.many = [v]; return "own"; });
}
`

const nameClashWant = `f own
g own
is true/false
cast own
casts own
ret own
items own
field own
list field own
f RuntimeError
g TypeError
is false/true
cast TypeError
casts TypeError
ret TypeError
items TypeError
field TypeError
list field TypeError
`

func TestImportAliasReusingAnotherModulesName_NamesTheImportedModulesType(t *testing.T) {
	native := "import http as main_http;\nimport web.http as main_web;\nimport io;\nimport donor as d;\n" +
		"let own = main_http.Request({\"path\": \"/\"});\nlet other = main_web.Request({\"path\": \"/\"});\n"
	users := map[string]string{
		"ncone.gb": "module ncone;\nexport class Item {}\n",
		"nctwo.gb": "module nctwo;\nexport class Item {}\n",
	}
	user := "import ncone;\nimport nctwo;\nimport io;\nimport donor as d;\nlet own = ncone.Item();\nlet other = nctwo.Item();\n"
	for _, tc := range []struct{ name, imports, req, other, main string }{
		{"no clash", "import http;\nimport web.http as wh;\n", "http.Request", "wh.Request", native},
		{"aliased native module", "import http as nh;\nimport web.http as http;\n", "nh.Request", "http.Request", native},
		{"from-imported native type", "from http import Request;\nimport web.http as http;\n", "Request", "http.Request", native},
		{"clash in the using file", "import http;\nimport web.http as wh;\n", "http.Request", "wh.Request", strings.NewReplacer("main_http", "nh", "main_web", "http").Replace(native)},
		{"swapped user modules", "import ncone as nctwo;\nimport nctwo as ncone;\n", "nctwo.Item", "ncone.Item", user},
		{"from-imported user type", "from ncone import Item;\nimport nctwo as ncone;\n", "Item", "ncone.Item", user},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			modules := map[string]string{"donor.gb": "module donor;\n" + tc.imports + strings.NewReplacer("REQ", tc.req, "OTHER", tc.other).Replace(nameClashUses)}
			for name, source := range users {
				modules[name] = source
			}

			// Act
			ev, vm := parityModuleOutputs(t, modules, tc.main+nameClashProbe)

			// Assert
			if ev != nameClashWant || vm != nameClashWant {
				t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, nameClashWant)
			}
		})
	}
}
