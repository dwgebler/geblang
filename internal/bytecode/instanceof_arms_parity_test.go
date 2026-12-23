package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func writeArmModules(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, source := range map[string]string{
		"one.gb": "module one;\nexport class C {}\nexport interface I {}\nexport enum E { A; }\nexport class Boom extends RuntimeError { func Boom(string m) { parent(m); } }\n",
		"two.gb": "module two;\nexport class C {}\nexport interface I {}\nexport enum E { A; }\nexport class Boom extends RuntimeError { func Boom(string m) { parent(m); } }\nexport type CorInt = C | int;\n",
		"rel.gb": "module rel;\nfrom one import C;\nexport class Client {}\nexport func test(any v): bool { return v instanceof (C | int); }\nexport func call(callable f, any v): string { return \"${test(v)} ${f(v)} ${test(v)}\"; }\nexport class Base { func has(any v): bool { return v instanceof (C | string); } }\nexport class Sub extends Base { }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestInstanceofArms_NameOneModulesType(t *testing.T) {
	const prelude = "import io;\nimport http;\nimport one;\nimport rel;\nimport two;\nfrom two import C as TC;\nclass Sub extends two.C implements two.I { }\nany c = one.C();\nany d = two.C();\n"
	for name, tc := range map[string]struct{ source, want string }{
		"union":              {"io.println(\"${c instanceof (two.C | int)} ${d instanceof (two.C | int)} ${1 instanceof (two.C | int)}\");\n", "false true true\n"},
		"intersection":       {"io.println(\"${c instanceof (two.C & two.C)} ${d instanceof (two.C & two.C)}\");\n", "false true\n"},
		"nullable arm":       {"io.println(\"${c instanceof (?two.C | int)} ${d instanceof (?two.C | int)} ${null instanceof (?two.C | int)} ${null instanceof (two.C | int)}\");\n", "false true true false\n"},
		"nested":             {"io.println(\"${c instanceof ((two.C | string) & two.C)} ${d instanceof ((two.C | string) & two.C)}\");\n", "false true\n"},
		"renamed import":     {"io.println(\"${c instanceof (TC | int)} ${d instanceof (TC | int)}\");\n", "false true\n"},
		"imported alias":     {"io.println(\"${c instanceof two.CorInt} ${d instanceof two.CorInt} ${1 instanceof two.CorInt}\");\n", "false true true\n"},
		"interface and enum": {"class J implements one.I { }\nio.println(\"${J() instanceof (two.I | int)} ${J() instanceof (one.I | int)} ${one.E.A instanceof (two.E | int)} ${one.E.A instanceof (one.E | int)}\");\n", "false true false true\n"},
		"subclass":           {"any s = Sub();\nio.println(\"${s instanceof (two.C | int)} ${s instanceof (one.C | int)} ${s instanceof (two.C & two.I)} ${s instanceof (two.C & one.I)}\");\n", "true false true false\n"},
		"errors":             {"any b = one.Boom(\"x\");\nio.println(\"${b instanceof (two.Boom | int)} ${b instanceof (one.Boom | int)} ${b instanceof (RuntimeError | int)}\");\n", "false true true\n"},
		"native class":       {"any mine = rel.Client();\nany real = http.newClient({});\nio.println(\"${mine instanceof (http.Client | int)} ${real instanceof (http.Client | int)} ${http.response(\"x\") instanceof (http.Response | int)}\");\n", "false true true\n"},
		"match":              {"func kind(any v): string { return match (v) { case two.C | int x => \"hit\"; default => \"miss\"; }; }\nio.println(\"${kind(c)} ${kind(d)} ${kind(3)}\");\n", "miss hit hit\n"},
		"collection arm":     {"io.println(\"${[c] instanceof (list<two.C> | int)} ${[d] instanceof (list<two.C> | int)}\");\n", "false true\n"},
		"generic function":   {"func g<T>(any v): bool { return v instanceof (T | int); }\nio.println(\"${g<two.C>(c)} ${g<two.C>(d)}\");\n", "false true\n"},
		"other module":       {"from two import C;\nfunc here(any v): bool { return v instanceof (C | int); }\nio.println(\"${here(c)} ${here(d)} ${rel.test(c)} ${rel.test(d)}\");\nio.println(rel.call(here, c));\nio.println(rel.call(here, d));\nio.println(\"${rel.Sub().has(c)} ${rel.Sub().has(d)} ${here(d)}\");\n", "false true true false\ntrue false true\nfalse true false\ntrue false true\n"},
		"body import":        {"func f(any v): bool { from one import C; return v instanceof (C | int); }\nfunc g(any v): bool { from two import C; return v instanceof (C | int); }\nio.println(\"${f(c)} ${g(c)} ${f(d)} ${g(d)}\");\n", "true false false true\n"},
		"body import list":   {"func f(any v): bool { from one import C; return v instanceof list<C>; }\nfunc g(any v): bool { from two import C; return v instanceof list<C>; }\nio.println(\"${f([c])} ${g([c])} ${f([d])} ${g([d])}\");\n", "true false false true\n"},
	} {
		t.Run(name, func(t *testing.T) {
			evaluated, compiled := parityOutputsModulesDir(t, writeArmModules(t), prelude+tc.source)

			if evaluated != tc.want || compiled != tc.want {
				t.Fatalf("evaluator %q, vm %q, want %q", evaluated, compiled, tc.want)
			}
		})
	}
}
