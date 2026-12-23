package bytecode_test

import (
	"strings"
	"testing"
)

const localAliasClashUses = `type R = TYPE;
type U = TYPE | int;
type L = list<TYPE>;
type D = dict<string, TYPE>;
type O = ?TYPE;
type N = R;
func inside(any v): string { type In = TYPE; return "${v instanceof In}"; }
func generic<T>(any v): string { return "${v instanceof T} ${v instanceof list<T>}"; }
for (v in [own as any, other]) {
    io.println("${v instanceof R} ${v instanceof U} ${[v] instanceof L} ${{"k": v} instanceof D} ${v instanceof O} ${v instanceof N} ${v instanceof TYPE}");
    io.println("${v instanceof (R | int)} ${[v] instanceof list<R>} ${v instanceof list<R>} ${inside(v)} ${generic<R>(v)} ${null instanceof O} ${1 instanceof U}");
    io.println(match (v) { case R => "R"; default => "other"; });
    io.println(match (v) { case U => "U"; default => "other"; });
    try { let c = v as R; io.println("cast"); } catch (Error e) { io.println(e.class); }
    try { R c = v; io.println("held"); } catch (Error e) { io.println(e.class); }
}
`

func TestLocalTypeAlias_ImportNameClash_NamesItsOwnType(t *testing.T) {
	modules := map[string]string{
		"lacone.gb": "module lacone;\nexport class Item {}\n",
		"lactwo.gb": "module lactwo;\nimport lacone;\nexport class Item {}\nexport func first(): any { return lacone.Item(); }\n",
	}
	requests := "let own = native.Request({\"path\": \"/\"});\nlet other = http.Request({\"path\": \"/\"});\n"
	cases := map[string]string{
		"native module":        "import http as native;\nimport web.http as http;\nimport io;\n" + requests,
		"native, other order":  "import web.http as http;\nimport http as native;\nimport io;\n" + requests,
		"program modules":      "import lacone as native;\nimport lactwo as lacone;\nimport io;\nlet own = native.Item();\nlet other = lacone.Item();\n",
		"program, other order": "import lactwo as lacone;\nimport lacone as native;\nimport io;\nlet own = lacone.first();\nlet other = lacone.Item();\n",
	}
	for name, imports := range cases {
		t.Run(name, func(t *testing.T) {
			typ := "native.Request"
			if strings.Contains(imports, "lacone") {
				typ = "native.Item"
			}
			ev, vm := parityModuleOutputs(t, modules, imports+strings.ReplaceAll(localAliasClashUses, "TYPE", typ))
			want := "true true true true true true true\ntrue true false true true false true true\nR\nU\ncast\nheld\n" +
				"false false false false false false false\nfalse false false false false false true true\nother\nother\nTypeError\nTypeError\n"
			if ev != want || vm != want {
				t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
			}
		})
	}
}
