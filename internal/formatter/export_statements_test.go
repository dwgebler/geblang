package formatter_test

import "testing"

func TestFormatExportedStatements(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"dict destructuring", `export let {name,age} = {"name": "Ada", "age": 36};`, `export let {name, age} = {"name": "Ada", "age": 36};`},
		{"const dict destructuring", "export const {x} = d;", "export const {x} = d;"},
		{"list destructuring", "export const [a,b] = [1, 2];", "export const [a, b] = [1, 2];"},
		{"bare names with one value", "export let a, b = [1, 2];", "export let a, b = [1, 2];"},
		{"bare names with several values", "export const a, b = 1, 2;", "export const a, b = 1, 2;"},
		{"trailing comment", "export let [a, b] = c; # pair", "export let [a, b] = c; # pair"},
		{"comment above", "# why\nexport let {a} = d;", "# why\nexport let {a} = d;"},
		{"docblock above", "/**\n * Both.\n */\nexport let {a, b} = d;", "/**\n * Both.\n */\nexport let {a, b} = d;"},
		{"comments inside the value", "export let [a, b] = [\n    1, # one\n    2, # two\n];", "export let [a, b] = [\n    1, # one\n    2, # two\n];"},
		{"nested in a block", "if (x) {\n    export let [a, b] = c;\n}", "if (x) {\n    export let [a, b] = c;\n}"},
		{"assignment to existing names", "export [a, b] = c;", "export [a, b] = c;"},
		{"control flow", "export if (x) { f(); }", "export if (x) {\n    f();\n}"},
		{"import", "export import a.b as c;", "export import a.b as c;"},
		{"expression", "export f(1);", "export f(1);"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := roundtrip(t, c.src+"\n")
			parseOK(t, got)
			if got != c.want+"\n" {
				t.Fatalf("got %q, want %q", got, c.want+"\n")
			}
		})
	}
}
