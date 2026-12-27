package bytecode_test

import "testing"

func TestIntegerLiteral_RunsTheOverloadWhoseReturnTypeFits(t *testing.T) {
	const module = `module afar;
export class Far { int q = 1; }
`
	const classes = `import io;
import afar;
class A {} class B extends A {} class D {}
class M {
    static func s(int a): A { io.print("int "); return A(); } static func s(float a): B { io.print("float "); return B(); }
    static func g(int a): string { io.print("int "); return "s"; } static func g(float a): D { io.print("float "); return D(); }
    static func w(int a, int b): A { io.print("int "); return A(); } static func w(float a, int b): B { io.print("float "); return B(); }
    static func v(string a): B { io.print("string "); return B(); } static func v(int a): A { io.print("int "); return A(); } static func v(decimal a): B { io.print("decimal "); return B(); }
    func k(int a): A { io.print("int "); return A(); } func k(float a): B { io.print("float "); return B(); }
}
class N extends M { func one(): B { return parent.k(1); } func named(): B { return parent.k(a: 1); } func plain(int n): B { return parent.k(n); } }
class F extends afar.Far { static func s(int a): A { io.print("int "); return A(); } static func s(float a): B { io.print("float "); return B(); } func k(int a): A { io.print("int "); return A(); } func k(float a): B { io.print("float "); return B(); } }
class G extends F { func one(): B { return parent.k(1); } func named(): B { return parent.k(a: 1); } }
M m = M(); any y = m; F f = F(); int n = 1; bool yes = true;
`
	const refused = "int type error: cannot assign A to B"
	for name, tc := range map[string]struct{ stmt, want string }{
		"static":                    {"B b = M.s(1);", "float ok"},
		"static named":              {"B b = M.s(a: 1);", "float ok"},
		"static negative":           {"B b = M.s(-1);", "float ok"},
		"static conditional":        {"B b = M.s(yes ? 1 : 2);", "float ok"},
		"static inherited":          {"B b = N.s(1);", "float ok"},
		"static second argument":    {"B b = M.w(1, 2);", "float ok"},
		"static variable":           {"B b = M.s(n);", refused},
		"static spread":             {"B b = M.s(...[1]);", "float ok"},
		"static int fits":           {"A a = M.s(1);", "int ok"},
		"static nothing fits":       {"A z = M.g(7);", "float type error: cannot assign D to A"},
		"other overload, negative":  {"B b = M.v(-1);", "decimal ok"},
		"other overload, branches":  {"B b = M.v(yes ? 1 : 2);", "decimal ok"},
		"instance":                  {"B b = m.k(1);", refused},
		"instance named":            {"B b = m.k(a: 1);", refused},
		"instance any":              {"B b = y.k(1);", refused},
		"parent":                    {"B b = N().one();", "float ok"},
		"parent named":              {"B b = N().named();", "float ok"},
		"parent variable":           {"B b = N().plain(1);", "int N.plain expects B return, got A"},
		"imported parent":           {"B b = F.s(1);", "float ok"},
		"imported parent, named":    {"B b = F.s(a: 1);", "float ok"},
		"imported parent, variable": {"B b = F.s(n);", refused},
		"imported parent, instance": {"B b = f.k(1);", refused},
		"imported ancestor":         {"B b = G().one();", "float ok"},
		"imported ancestor, named":  {"B b = G().named();", "float ok"},
	} {
		t.Run(name, func(t *testing.T) {
			ev, vm := parityModuleOutputs(t, map[string]string{"afar.gb": module}, classes+"try { "+tc.stmt+` io.println("ok"); } catch (Error e) { io.println(e.message); }`+"\n")

			if ev != tc.want+"\n" || vm != tc.want+"\n" {
				t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, tc.want)
			}
		})
	}
}
