package bytecode_test

import (
	"strings"
	"testing"
)

const tiedEnumAndHooks = `export enum Mode {
    On;
    func k(int a): int { return 1; }
    func k(int a): string { return "s"; }
    func near(float a): string { return "float"; }
    func near(int a): string { return "int"; }
    func keys(int a, int b = 1): string { return "ab"; }
    func keys(int a, int c = 2, int d = 3): string { return "acd"; }
}
export class Hooks {
    func __index(int i): int { return 1; }
    func __index(int i): string { return "s"; }
    func __setIndex(int i, any v): int { return 1; }
    func __setIndex(int i, any v): string { return "s"; }
    func __contains(any v): bool { return true; }
    func __contains(any v): any { return true; }
    func __get(string n): int { return 1; }
    func __get(string n): string { return "s"; }
    func __set(string n, any v): int { return 1; }
    func __set(string n, any v): string { return "s"; }
    func __call(string n, list<any> a): int { return 1; }
    func __call(string n, list<any> a): string { return "s"; }
    static func __callStatic(string n, list<any> a): int { return 1; }
    static func __callStatic(string n, list<any> a): string { return "s"; }
    func __invoke(int a): int { return 1; }
    func __invoke(int a): string { return "s"; }
    func __add(any o): int { return 1; }
    func __add(any o): string { return "s"; }
    func __eq(any o): bool { return true; }
    func __eq(any o): any { return true; }
    func __lt(any o): bool { return true; }
    func __lt(any o): any { return true; }
    func __neg(): int { return 1; }
    func __neg(): string { return "s"; }
}
`

func TestTiedEnumMethodsAndHooks_AreAmbiguousInEveryCallForm(t *testing.T) {
	module := map[string]string{"tied.gb": "module tied;\n" + tiedEnumAndHooks}
	local := strings.ReplaceAll(tiedEnumAndHooks, "export ", "")
	for name, tc := range map[string]struct{ body, want string }{
		"enum positional":       {"PMode.On.k(1);", "ambiguous overload for Mode.k"},
		"enum named":            {"PMode.On.k(a: 1);", "ambiguous overload for Mode.k"},
		"enum list spread":      {"PMode.On.k(...[1]);", "ambiguous overload for Mode.k"},
		"enum dict spread":      {"PMode.On.k(...{\"a\": 1});", "ambiguous overload for Mode.k"},
		"enum through any":      {"any m = PMode.On; m.k(a: 1);", "ambiguous overload for Mode.k"},
		"enum method value":     {"let f = PMode.On.k; f(a: 1);", "ambiguous overload for Mode.k"},
		"enum default":          {"PMode.On.keys(a: 1);", "ambiguous overload for Mode.keys"},
		"enum expected, named":  {"string s = PMode.On.k(a: 1); io.println(s);", "s"},
		"enum expected, spread": {"int n = PMode.On.k(...[1]); io.println(n);", "1"},
		"enum exact int, named": {"io.println(PMode.On.near(a: 1));", "int"},
		"enum fewest dropped":   {"io.println(PMode.On.keys(...{\"a\": 1, \"c\": 2}));", "acd"},
		"index":                 {"RECV[1];", "ambiguous overload for CLASS.__index"},
		"index assignment":      {"RECV[1] = 2;", "ambiguous overload for CLASS.__setIndex"},
		"in":                    {"let r = 1 in RECV;", "ambiguous overload for CLASS.__contains"},
		"missing field":         {"any o = RECV; o.zed;", "ambiguous overload for CLASS.__get"},
		"missing field write":   {"any o = RECV; o.zed = 1;", "ambiguous overload for CLASS.__set"},
		"missing method":        {"any o = RECV; o.zed(1);", "ambiguous overload for CLASS.__call"},
		"missing static":        {"TYPE.zed(1);", "ambiguous overload for CLASS.__callStatic"},
		"invoke":                {"RECV(1);", "ambiguous overload for CLASS.__invoke"},
		"operator":              {"let r = RECV + 1;", "ambiguous overload for CLASS.__add"},
		"equality":              {"let r = RECV == 1;", "ambiguous overload for CLASS.__eq"},
		"comparison":            {"let r = RECV < 1;", "ambiguous overload for CLASS.__lt"},
		"negation":              {"let r = -RECV;", "ambiguous overload for CLASS.__neg"},
		"method, expected":      {"any o = RECV; string s = o.zed(1); io.println(s);", "s"},
		"static, expected":      {"string s = TYPE.zed(1); io.println(s);", "s"},
	} {
		for place, setup := range map[string]struct{ head, prefix, class, typ string }{
			"local":           {local, "", "Hooks", "Hooks"},
			"imported":        {"import tied;\n", "tied.", "Hooks", "tied.Hooks"},
			"subclass":        {local + "class Sub extends Hooks {}\n", "", "Sub", "Sub"},
			"imported parent": {"import tied;\nclass Sub extends tied.Hooks {}\n", "tied.", "Sub", "Sub"},
		} {
			t.Run(name+", "+place, func(t *testing.T) {
				fill := strings.NewReplacer("PMode", setup.prefix+"Mode", "RECV", "h", "TYPE", setup.typ, "CLASS", setup.class)
				source := "import io;\n" + setup.head + setup.typ + " h = " + setup.typ + "();\ntry { " + fill.Replace(tc.body) + " } catch (Error e) { io.println(e.message); }\n"

				ev, vm := parityModuleOutputs(t, module, source)

				if want := fill.Replace(tc.want) + "\n"; ev != want || vm != want {
					t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
				}
			})
		}
	}
}
