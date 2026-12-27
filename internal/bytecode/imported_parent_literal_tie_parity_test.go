package bytecode_test

import "testing"

func TestIntegerLiteral_SettlesATieAcrossAnImportedParent(t *testing.T) {
	modules := map[string]string{
		"roots.gb": `module roots;
export class Root {
    func deep(int a): string { return "root int"; }
    func deep(any a): string { return "root any"; }
}
`,
		"afar.gb": `module afar;
import roots;
export class Far extends roots.Root {
    string made = "";
    func Far(int a) { this.made = "int"; }
    func Far(any a) { this.made = "any"; }
    func Far(float a) { this.made = "float"; }
    func k(int a): string { return "far int"; }
    func k(any a): string { return "far any"; }
    static func s(int a): string { return "far int"; }
    static func s(any a): string { return "far any"; }
    func theirs(float a): string { return "far float"; }
    static func theirsStatic(float a): string { return "far float"; }
    func deep(string a): string { return "far string"; }
    func both(int a): string { return "far int"; }
    func both(?float a): string { return "far ?float"; }
    func both(decimal a): string { return "far decimal"; }
    func some(int a): float { return 1.0f; }
    func some(any a): string { return "far any"; }
}
`}
	const classes = `import io;
import afar;
class F extends afar.Far {
    func F() { parent("s"); }
    func k(float a): string { return "own float"; }
    static func s(float a): string { return "own float"; }
    func theirs(int a, int b = 2): string { return "own int"; }
    func theirs(any a): string { return "own any"; }
    static func theirsStatic(int a): string { return "own int"; }
    static func theirsStatic(int ...a): string { return "own many"; }
    func deep(decimal a): string { return "own decimal"; }
    func both(?int a): string { return "own ?int"; }
    func both(any a): string { return "own any"; }
    func some(float a): string { return "own float"; }
}
class G extends F {
    func one(): string { return parent.k(1); }
    func named(): string { return parent.k(a: 1); }
    func variable(int n): string { return parent.k(a: n); }
    func some(bool a): string { string fitting = parent.some(1); return fitting; }
}
class Made extends afar.Far { func Made() { parent(a: 1); } }
class MadePlain extends afar.Far { func MadePlain() { parent(1); } }
F f = F(); any y = f; G g = G(); int n = 1; bool yes = true;
`
	const tied = "ambiguous overload for "
	for name, tc := range map[string]struct{ call, want string }{
		"instance":                         {"f.k(1)", "own float"},
		"instance, named":                  {"f.k(a: 1)", "own float"},
		"instance, negative":               {"f.k(a: -1)", "own float"},
		"instance, branches":               {"f.k(a: yes ? 1 : 2)", "own float"},
		"any receiver":                     {"y.k(1)", "own float"},
		"any receiver, named":              {"y.k(a: 1)", "own float"},
		"inherited":                        {"g.k(1)", "own float"},
		"inherited, named":                 {"g.k(a: 1)", "own float"},
		"static":                           {"F.s(1)", "own float"},
		"static, named":                    {"F.s(a: 1)", "own float"},
		"inherited static":                 {"G.s(1)", "own float"},
		"inherited static, named":          {"G.s(a: 1)", "own float"},
		"parent":                           {"g.one()", "own float"},
		"parent, named":                    {"g.named()", "own float"},
		"own tie, imported float":          {"f.theirs(1)", "far float"},
		"own tie, imported float, named":   {"f.theirs(a: 1)", "far float"},
		"own tie, imported static":         {"F.theirsStatic(1)", "far float"},
		"tie two modules away":             {"f.deep(1)", "own decimal"},
		"tie two modules away, named":      {"f.deep(a: 1)", "own decimal"},
		"two imported conversions tie":     {"f.both(1)", tied + "F.both"},
		"expected return settles it first": {"g.some(true)", "far any"},
		"parent constructor":               {"Made().made", "float"},
		"parent constructor, positional":   {"MadePlain().made", "float"},
		"imported constructor":             {"afar.Far(1).made", "float"},
		"imported constructor, named":      {"afar.Far(a: 1).made", "float"},
		"imported instance":                {"afar.Far(1).k(1)", tied + "Far.k"},
		"variable":                         {"f.k(n)", tied + "F.k"},
		"variable, named":                  {"f.k(a: n)", tied + "F.k"},
		"parent variable":                  {"g.variable(1)", tied + "F.k"},
		"spread":                           {"f.k(...[1])", tied + "F.k"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityModuleOutputs(t, modules, classes+"try { io.println("+tc.call+"); } catch (Error e) { io.println(e.message); }\n")

			if ev != tc.want+"\n" || vm != tc.want+"\n" {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, tc.want)
			}
		})
	}
}

func TestIntegerLiteral_SettlesATieOfANamedCallInOneFile(t *testing.T) {
	const classes = `import io;
class P {
    string made = "";
    func P(int a) { this.made = "int"; }
    func P(any a) { this.made = "any"; }
    func P(float a) { this.made = "float"; }
    func k(int a, int b = 2): string { return "int"; }
    func k(any a): string { return "any"; }
    static func s(int a): string { return "int"; }
    static func s(int ...a): string { return "many"; }
    func two(float a, int b): string { return "float, int"; }
    func two(float a, any b): string { return "float, any"; }
    func two(float a, float b): string { return "float, float"; }
}
class M extends P {
    func M() { parent(a: 1); }
    func k(float a): string { return "float"; }
    static func s(decimal a): string { return "decimal"; }
    func up(): string { return parent.two(a: 1, b: 1); }
}
enum Size {
    Small;
    func k(int a): string { return "int"; }
    func k(any a): string { return "any"; }
    func k(float a): string { return "float"; }
}
M m = M(); int n = 1;
`
	for name, tc := range map[string]struct{ call, want string }{
		"method":              {"m.k(a: 1)", "float"},
		"static":              {"M.s(a: 1)", "decimal"},
		"constructor":         {"P(a: 1).made", "float"},
		"parent constructor":  {"m.made", "float"},
		"parent, fewest left": {"m.up()", "float, float"},
		"enum method":         {"Size.Small.k(a: 1)", "float"},
		"variable":            {"m.k(a: n)", "ambiguous overload for M.k"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityOutputs(t, classes+"try { io.println("+tc.call+"); } catch (Error e) { io.println(e.message); }\n")

			if ev != tc.want+"\n" || vm != tc.want+"\n" {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, tc.want)
			}
		})
	}
}
