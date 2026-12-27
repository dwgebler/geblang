package check

import (
	"path/filepath"
	"strings"
	"testing"

	"geblang/internal/modules"
)

func TestSource_TypeParameterNamedLikeAType_ChecksTheParameter(t *testing.T) {
	const generic = `class Shape { }
interface Source<Item> { func one(): Item; }
class Words implements Source<string> { func one(): string { return "w"; } }
class Box<Item> { Item value; func Box(Item value) { this.value = value; } func get(): Item { return this.value; } }
func hold<Item>(list<Item> all): list<Shape> { list<Shape> out = all; return out; }
func wrap<Item>(Item value): list<Item> { return [value]; }
`
	declarations := map[string]string{
		"class":     "class Item { func only(): int { return 1; } }\n",
		"interface": "interface Item { func only(): int; }\n",
		"enum":      "enum Item { One; }\n",
	}
	cases := []struct{ name, use, want string }{
		{"accepts any type argument", `list<string> l = wrap("a"); string s = Box<string>("a").get();`, ""},
		{"checks the bound method result", `int n = Box<string>("a").get();`, "cannot assign string to int n"},
		{"checks the bound field", `int n = Box<string>("a").value;`, "cannot assign string to int n"},
		{"checks the inferred result", `list<int> l = wrap("a");`, "no matching overload for wrap returning list<int>"},
		{"names the parameter as written", `class Half implements Source<int> { } func f<Item>(Item x): string { return x; }`, "class Half implements Source but is missing compatible method one():Item; cannot return Item from f returning string"},
		{"leaves a value of the parameter to the run", `func take(Item x): int { return 1; } func f<Item>(Item x): Item { Item y = x; take(x); return y; }`, ""},
		{"refuses the parameter for an unrelated type", `func take(Shape x, Item y): int { return 1; } func f<Item>(Item x): int { return take(x, x); }`, "no matching overload for take: got (type parameter Item, type parameter Item), expected (Shape, Item)"},
	}
	for kind, declaration := range declarations {
		for _, tc := range cases {
			t.Run(kind+" "+tc.name, func(t *testing.T) {
				dir := t.TempDir()
				_, diags := Source(filepath.Join(dir, "main.gb"), declaration+generic+tc.use, Options{CrossModule: true, Resolver: modules.NewResolver([]string{dir})})
				var messages []string
				for _, d := range diags {
					messages = append(messages, d.Message)
				}
				if got := strings.Join(messages, "; "); got != tc.want {
					t.Errorf("diagnostics = %q, want %q", got, tc.want)
				}
			})
		}
	}
}

func TestSource_TypeParameterNamedLikeAType_NamesAClashOnce(t *testing.T) {
	dir := t.TempDir()
	const source = `class Item { }
class Other { }
func two<Item>(Item a, Item b): int { return 1; }
two(Other(), Item());
`

	_, diags := Source(filepath.Join(dir, "main.gb"), source, Options{CrossModule: true, Resolver: modules.NewResolver([]string{dir})})

	const want = "type parameter Item of two is bound to both Other and Item"
	if len(diags) == 0 || diags[0].Message != want {
		t.Fatalf("diagnostics = %v, want %q first", diags, want)
	}
}
