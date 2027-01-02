package semantic_test

import (
	"strings"
	"testing"
)

const narrowedTypesPrelude = `class Animal { func say(): string { return "a"; } }
class Dog extends Animal {}
class Box<T> {
    T value;
    func Box(T v) { this.value = v; }
    func put(T v): void { this.value = v; }
}
type Ints = list<int>;
type Num = int|float;
type MaybeDog = ?Dog;
class Reader {
    func ints(list<int> x): void {}
    func row(dict<string, any> x): void {}
    func dogs(list<Dog> x): void {}
    func box(Box<int> x): void {}
    static func all(list<any> x): void {}
}
func plainStrings(list<string> x): void {}
func plainDogs(list<Dog> x): void {}
func pair<T>(list<T> x, T y): void {}
func plainBox(Box<string> x): void {}
`

func TestNarrowedValueFitsTheTypeItWasTestedAgainst(t *testing.T) {
	cases := map[string]string{
		"dict":                 `if (v instanceof dict<string, any>) { dict<string, any> w = v; Reader().row(v); }`,
		"list":                 `if (v instanceof list<int>) { list<int> w = v; Reader().ints(v); Reader.all(v); }`,
		"set":                  `if (v instanceof set<int>) { set<int> w = v; }`,
		"nested":               `if (v instanceof dict<string, list<int>>) { dict<string, list<int>> w = v; }`,
		"list of class":        `if (v instanceof list<Dog>) { list<Dog> w = v; list<Animal> a = v; Reader().dogs(v); }`,
		"union elements":       `if (v instanceof list<int|string>) { list<int|string> w = v; }`,
		"alias":                `if (v instanceof Ints) { list<int> w = v; Ints i = v; }`,
		"union alias":          `if (v instanceof Num) { Num n = v; }`,
		"nullable":             `if (v instanceof ?list<int>) { ?list<int> w = v; if (v != null) { list<int> x = v; } }`,
		"nullable class":       `if (v instanceof ?Dog) { ?Dog w = v; }`,
		"nullable alias":       `if (v instanceof MaybeDog) { MaybeDog w = v; }`,
		"generic class":        `if (v instanceof Box<int>) { Box<int> w = v; Reader().box(v); }`,
		"function type":        `if (v instanceof func(int): int) { func(int): int w = v; }`,
		"early return":         `if (!(v instanceof list<int>)) { return; } list<int> w = v;`,
		"and":                  `if (v instanceof list<int> && true) { list<int> w = v; }`,
		"or early return":      `if (!(v instanceof list<int>) || v.isEmpty()) { return; } list<int> w = v;`,
		"while":                `while (v instanceof list<int>) { list<int> w = v; break; }`,
		"ternary":              `list<int> w = v instanceof list<int> ? v : [];`,
		"assignment":           `list<int> w = []; if (v instanceof list<int>) { w = v; }`,
		"collection literal":   `if (v instanceof list<int>) { dict<string, list<int>> w = {"a": v}; }`,
		"declared with a type": `list<any> xs = [1]; if (xs instanceof list<int>) { list<int> w = xs; }`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			diagnostics := analyzeInput(t, narrowedTypesPrelude+"func f(any v): void { "+body+" }\n")

			if len(diagnostics) != 0 {
				t.Fatalf("unexpected diagnostics: %v", diagnostics)
			}
		})
	}
}

func TestNarrowedReturnFitsTheDeclaredResult(t *testing.T) {
	source := narrowedTypesPrelude + `func row(any v): dict<string, any> {
    if (v instanceof dict<string, any>) { return v; }
    return {};
}
func items<T>(any v): list<T> {
    if (v instanceof list<T>) { return v; }
    return [];
}
`

	diagnostics := analyzeInput(t, source)

	if len(diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %v", diagnostics)
	}
}

func TestNarrowedCollectionKeepsAcceptingWhatTheRuntimeAccepts(t *testing.T) {
	cases := map[string]string{
		"index write":         `if (v instanceof list<int>) { v[0] = "x"; }`,
		"dict key write":      `if (v instanceof dict<string, int>) { v[5] = "x"; v.set(5, "x"); }`,
		"push":                `if (v instanceof list<int>) { v.push("x"); }`,
		"push on a copy":      `if (v instanceof list<int>) { v.copy().push("x"); v.chunk(1).push("x"); }`,
		"push through a let":  `if (v instanceof list<int>) { let w = v; w.push("x"); w = ["y"]; }`,
		"set add":             `if (v instanceof set<int>) { v.add("x"); }`,
		"reassignment":        `if (v instanceof list<int>) { v = "s"; }`,
		"elements":            `if (v instanceof list<int>) { for (x in v) { string s = x; } string t = v[0]; }`,
		"plain function":      `if (v instanceof list<int>) { plainStrings(v); }`,
		"function of subtype": `if (v instanceof list<Animal>) { plainDogs(v); }`,
		"generic function":    `if (v instanceof list<int>) { pair(v, "x"); }`,
		"nullable member":     `if (v instanceof ?Dog) { v.say(); }`,
		"union member":        `if (v instanceof list<int>|string) { v.length(); }`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			diagnostics := analyzeInput(t, narrowedTypesPrelude+"func f(any v): void { "+body+" }\n")

			if len(diagnostics) != 0 {
				t.Fatalf("unexpected diagnostics: %v", diagnostics)
			}
		})
	}
}

func TestNarrowedValueIsRefusedWhereItCannotFit(t *testing.T) {
	cases := map[string]struct{ body, want string }{
		"other element type": {`if (v instanceof list<int>) { list<string> w = v; }`, "cannot assign list<int> to list<string> w"},
		"other kind":         {`if (v instanceof list<int>) { string w = v; }`, "cannot assign list<int> to string w"},
		"null may remain":    {`if (v instanceof ?list<int>) { dict<string, int> w = v; }`, "cannot assign ?list<int> to dict<string, int> w"},
		"declared elements":  {`list<int> xs = [1]; if (xs instanceof list<int>) { xs.push("x"); }`, "cannot use string as list<int>.push element of xs"},
		"generic class":      {`if (v instanceof Box<int>) { plainBox(v); }`, "plainBox expects Box<string> for argument 1, got Box<int>"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			diagnostics := analyzeInput(t, narrowedTypesPrelude+"func f(any v): void { "+tc.body+" }\n")

			if len(diagnostics) != 1 || !strings.HasPrefix(diagnostics[0].Message, tc.want) {
				t.Fatalf("diagnostics = %v, want %q", diagnostics, tc.want)
			}
		})
	}
}
