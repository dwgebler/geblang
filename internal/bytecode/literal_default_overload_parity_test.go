package bytecode_test

import "testing"

func TestIntegerLiteralArgument_ChoosesTheIntOverloadThatHasDefaults(t *testing.T) {
	const module = `module ranged;
export class Far { func k(float a): string { return "float"; } func k(int a, int b = 2): string { return "int"; } }
`
	const classes = `import io;
import ranged;
class C { func k(float a): string { return "float"; } func k(int a, int b = 2): string { return "int"; } static func s(float a): string { return "float"; } static func s(int a, int b = 2): string { return "int"; } }
class Child extends C {}
class Rest { func k(float a): string { return "float"; } func k(int ...a): string { return "ints"; } }
class Base { func k(float a): string { return "float"; } }
class Wider extends Base { func k(int a, int b = 2): string { return "int"; } func up(): string { return parent.k(1); } }
class Lone { func k(float a, int b = 2): string { return "${typeof(a)} ${b}"; } }
class Words { func k(float a): string { return "float"; } func k(string ...a): string { return "strings"; } }
class Task2 { async func k(float a): string { return "float"; } async func k(int a, int b = 2): string { return "int"; } }
C c = C(); Child d = Child(); Rest r = Rest(); Base b = Wider(); Wider w = Wider(); Lone l = Lone(); Words s = Words(); Task2 q = Task2(); ranged.Far f = ranged.Far(); any a = c; bool yes = true;
`
	for name, tc := range map[string]struct{ expr, want string }{
		"typed variable":    {"c.k(1)", "int"},
		"any variable":      {"a.k(1)", "int"},
		"constructed":       {"C().k(1)", "int"},
		"named":             {"c.k(a: 1)", "int"},
		"optional chaining": {"c?.k(1)", "int"},
		"conditional":       {"c.k(yes ? 1 : 2)", "int"},
		"subclass":          {"d.k(1)", "int"},
		"imported class":    {"f.k(1)", "int"},
		"static":            {"C.s(1)", "int"},
		"variadic int":      {"r.k(1)", "ints"},
		"variadic string":   {"s.k(1)", "float"},
		"added by subclass": {"b.k(1)", "int"},
		"subclass receiver": {"w.k(1)", "int"},
		"parent call":       {"w.up()", "float"},
		"only float fits":   {"l.k(1)", "float 2"},
		"float literal":     {"c.k(1.0f)", "float"},
		"both arguments":    {"c.k(1, 3)", "int"},
		"async":             {"await q.k(1)", "int"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityModuleOutputs(t, map[string]string{"ranged.gb": module}, classes+"io.println("+tc.expr+");\n")

			if ev != tc.want+"\n" || vm != tc.want+"\n" {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, tc.want)
			}
		})
	}
}
