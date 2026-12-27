package bytecode_test

import (
	"fmt"
	"testing"
)

const methodReturnDecls = `module kinds;
export class A { func id(): string { return "A"; } }
export class SubA extends A { func id(): string { return "SubA"; } }
export class B { func id(): string { return "B"; } }
export interface Picker {
    func k(int a): A;
    func k(int a): B;
}
export class M implements Picker {
    func k(int a): A { return A(); }
    func k(int a): B { return B(); }
    static func s(int a): A { return A(); }
    static func s(int a): B { return B(); }
    func __invoke(int a): A { return A(); }
    func __invoke(int a): B { return B(); }
}
export class Child extends M {}
export class Own extends M {
    func k(int a): A { return SubA(); }
    func k(int a): B { return B(); }
    static func s(int a): A { return SubA(); }
    static func s(int a): B { return B(); }
}
export class Upper extends Child {
    func up(int a): string { A x = parent.k(a); B y = parent.k(a: a); return x.id() + y.id(); }
}
export enum Mode {
    On, Off;
    func k(int a): A { return A(); }
    func k(int a): B { return B(); }
}
export func fresh(): M { return M(); }
`

var methodReturnCalls = []struct{ name, setup, call, first string }{
	{"instance", "%[1]sM m = %[1]sM();", "m.k(1)", "A"},
	{"temporary", "", "%[1]sM().k(1)", "A"},
	{"function result", "", "%[1]sfresh().k(1)", "A"},
	{"static", "", "%[1]sM.s(1)", "A"},
	{"inherited", "", "%[1]sChild().k(1)", "A"},
	{"inherited static", "", "%[1]sChild.s(1)", "A"},
	{"overridden", "", "%[1]sOwn().k(1)", "SubA"},
	{"overridden static", "", "%[1]sOwn.s(1)", "SubA"},
	{"interface receiver", "%[1]sPicker p = %[1]sOwn();", "p.k(1)", "SubA"},
	{"untyped receiver", "any u = %[1]sM();", "u.k(1)", "A"},
	{"nullable receiver", "?%[1]sM q = %[1]sM();", "q?.k(1)", "A"},
	{"object call", "%[1]sM v = %[1]sM();", "v(1)", "A"},
	{"method value", "callable f = %[1]sM().k;", "f(1)", "A"},
	{"enum", "", "%[1]sMode.On.k(1)", "A"},
	{"named argument", "", "%[1]sOwn().k(a: 1)", "SubA"},
	{"named static argument", "", "%[1]sOwn.s(a: 1)", "SubA"},
	{"spread argument", "", "%[1]sOwn().k(...[1])", "SubA"},
	{"dict spread argument", "", `%[1]sChild().k(...{"a": 1})`, "A"},
	{"spread static argument", "", "%[1]sChild.s(...[1])", "A"},
}

func methodReturnProgram(prefix, setup, call string) string {
	return fmt.Sprintf(setup+"\n", prefix) + fmt.Sprintf(`%[1]sA x = `+call+`;
%[1]sB y = `+call+`;
func give(): %[1]sB { return `+call+`; }
func take(%[1]sB b): string { return b.id(); }
io.println(x.id() + " " + y.id() + " " + give().id() + " " + take(`+call+`));
`, prefix)
}

func TestMethodOverloadsDifferingByReturn_AreChosenByExpectedType(t *testing.T) {
	for _, tc := range methodReturnCalls {
		local := "import io;\n" + methodReturnDecls[len("module kinds;\n"):]
		eval, vm := parityOutputs(t, local+methodReturnProgram("", tc.setup+"/* %[1]s */", tc.call))

		if want := tc.first + " B B B\n"; eval != want || vm != want {
			t.Fatalf("%s: evaluator %q, vm %q, want %q", tc.name, eval, vm, want)
		}
	}
}

func TestImportedMethodOverloadsDifferingByReturn_AreChosenByExpectedType(t *testing.T) {
	for _, tc := range methodReturnCalls {
		eval, vm := parityModuleOutputs(t, map[string]string{"kinds.gb": methodReturnDecls},
			"import io;\nimport kinds;\n"+methodReturnProgram("kinds.", tc.setup+"/* %[1]s */", tc.call))

		if want := tc.first + " B B B\n"; eval != want || vm != want {
			t.Fatalf("%s: evaluator %q, vm %q, want %q", tc.name, eval, vm, want)
		}
	}
}

func TestSubclassInAnotherModule_ReachesInheritedReturnOverloads(t *testing.T) {
	modules := map[string]string{"kinds.gb": methodReturnDecls, "middle.gb": `module middle;
import kinds;
export class Mid extends kinds.M { func k(string a): int { return 5; } }
`}
	eval, vm := parityModuleOutputs(t, modules, `import io;
import kinds;
import middle;
class Leaf extends middle.Mid {
    static func s(string a): int { return 7; }
    func up(int a): string { kinds.A x = parent.k(a); kinds.B y = parent.k(a: a); return x.id() + y.id(); }
}
any untyped = Leaf();
for (int i in [1, 2]) {
    kinds.A a = Leaf().k(i); kinds.B b = Leaf().k(i); kinds.B n = Leaf().k(a: i); kinds.B d = untyped.k(...{"a": i});
    kinds.A s = Leaf.s(i); kinds.B t = Leaf.s(a: i); int own = Leaf.s("x"); int middle = Leaf().k("x");
    io.println("${a.id()} ${b.id()} ${n.id()} ${d.id()} ${s.id()} ${t.id()} ${own} ${middle} ${Leaf().up(1)} ${kinds.Upper().up(1)}");
}
`)

	const line = "A B B B A B 7 5 AB AB\n"
	if eval != line+line || vm != line+line {
		t.Fatalf("evaluator %q, vm %q, want %q twice", eval, vm, line)
	}
}

func TestSubclassMethod_ReplacesEveryParentOverloadWithItsParameters(t *testing.T) {
	const parent = `module kinds;
export class A {} export class SubA extends A {} export class B {}
export class M { func k(int a): A { return A(); } func k(int a): B { return B(); } }
`
	const child = `class C extends %[1]sM { func k(int a): %[1]sA { return %[1]sSubA(); } }
%[1]sA a = C().k(1);
C().k(1);
io.println(typeof(a));
try { %[1]sB b = C().k(1); io.println("ran"); } catch (Error e) { io.println(e.class); }
`
	localEval, localVM := parityOutputs(t, "import io;\n"+parent[len("module kinds;\n"):]+fmt.Sprintf(child, ""))
	importedEval, importedVM := parityModuleOutputs(t, map[string]string{"kinds.gb": parent}, "import io;\nimport kinds;\n"+fmt.Sprintf(child, "kinds."))

	const want = "SubA\nTypeError\n"
	for _, got := range []string{localEval, localVM, importedEval, importedVM} {
		if got != want {
			t.Fatalf("local %q %q, imported %q %q, want %q", localEval, localVM, importedEval, importedVM, want)
		}
	}
}

func TestMethodReturnChoice_FollowsTypesDefaultsAndGenerics(t *testing.T) {
	eval, vm := parityOutputs(t, `import io;
class A {} class SubA extends A {} class B {}
type Alias = B;
class M<T> {
    T held;
    func M(T held) { this.held = held; }
    func d(int a, int b = 2): string { return "string ${b}"; }
    func d(int a, int b = 2): int { return b; }
    func n(int a): ?A { return null; }
    func n(int a): B { return B(); }
    func u(int a): A|int { return 4; }
    func u(int a): B { return B(); }
    func g(string a): T { return this.held; }
    func g(int a): B { return B(); }
    func g(int a): A { return A(); }
    func w(string a): A { return A(); }
    func w(any a): B { return B(); }
    func e(int a): A { return A(); }
    func e(int a): SubA { return SubA(); }
}
M<string> m = M<string>("held");
string d1 = m.d(1); int d2 = m.d(1); int d3 = m.d(1, b: 7);
?A n1 = m.n(1); B n2 = m.n(1); Alias n3 = m.n(1);
int|string u1 = m.u(1); ?B u2 = m.u(1);
B g1 = m.g(1); string g2 = m.g("x");
A w1 = m.w("x"); B w2 = m.w("x"); B w3 = m.w(1);
A e1 = m.e(1); SubA e2 = m.e(1);
io.println("${d1} ${d2} ${d3} ${n1 == null} ${typeof(n2)} ${typeof(n3)} ${u1} ${typeof(u2)} ${typeof(g1)} ${g2}");
io.println("${typeof(w1)} ${typeof(w2)} ${typeof(w3)} ${typeof(e1)} ${typeof(e2)}");
`)

	const want = "string 2 2 7 true B B 4 B B held\nA B B A SubA\n"
	if eval != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", eval, vm, want)
	}
}

func TestMethodReturnChoice_WithoutExpectedTypeIsAmbiguous(t *testing.T) {
	for _, call := range []string{"m.k(1);", "let r = m.k(1);", "M.s(1);", "Child().k(1);", "m.k(...[1]);", "any r = m.k(1);", "m.outer();", "[1].map(m.k);", "B b = m.nested(1);"} {
		eval, vm := parityOutputs(t, `import io;
class A {} class B {}
class M {
    func k(int a): A { return A(); }
    func k(int a): B { return B(); }
    static func s(int a): A { return A(); }
    static func s(int a): B { return B(); }
    func outer(): void { this.k(1); }
    func nested(int a): A { this.k(1); return A(); }
    func nested(int a): B { this.k(1); return B(); }
}
class Child extends M {}
M m = M();
try { `+call+` io.println("ran"); } catch (Error e) { io.println(e.message); }
`)

		if eval != vm || eval == "ran\n" || len(eval) < 9 || eval[:9] != "ambiguous" {
			t.Fatalf("%s: evaluator %q, vm %q, want an ambiguous overload error", call, eval, vm)
		}
	}
}

func TestMethodOverloads_AcceptedBeforeKeepTheirChoice(t *testing.T) {
	eval, vm := parityOutputs(t, `import io;
interface Cap { func cap(): int; }
class A {} class Impl extends A implements Cap { func cap(): int { return 1; } }
class M {
    func narrow(int a): Cap { return Impl(); }
    func narrow(string a): A { return A(); }
    func pick(int a): string { return "int"; }
    func pick(any a): string { return "any"; }
    func own(any a): any { return "base"; }
}
class D extends M {
    func own(any a): any { return "derived"; }
    func pick(any a): any { return "child"; }
}
any m = M();
A a = m.narrow(1);
string s = D().own(1);
string p = D().pick("x");
io.println("${typeof(a)} ${s} ${p}");
`)

	const want = "Impl derived child\n"
	if eval != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", eval, vm, want)
	}
}

func TestMethodReturnChoice_ComesAfterTheMostDerivedClass(t *testing.T) {
	eval, vm := parityOutputs(t, `import io;
class A {} class SubA extends A {}
class M { func k(any a): SubA { io.print("parent "); return SubA(); } }
class C extends M { func k(int a): A { io.print("child "); return SubA(); } }
SubA fits = C().k("x");
SubA nearer = C().k(1);
A plain = C().k(1);
io.println(typeof(nearer));
`)

	const want = "parent child child SubA\n"
	if eval != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", eval, vm, want)
	}
}

func TestMethodReturnChoice_ReachesAsyncGeneratorAndDecoratedMethods(t *testing.T) {
	eval, vm := parityOutputs(t, `import io;
import async;
class A {} class B {}
func plain(callable f): callable { return f; }
class M {
    async func later(int a): A { return A(); }
    func later(int a): B { return B(); }
    @plain func wrapped(int a): A { return A(); }
    @plain func wrapped(int a): B { return B(); }
    func fold(callable f): B { f(); return B(); }
    func fold(callable f): A { f(); return A(); }
}
M m = M();
B now = m.later(1);
B wrapped = m.wrapped(1);
func inner(): void { try { m.wrapped(1); io.println("ran"); } catch (Error e) { io.println(e.message); } }
A folded = m.fold(inner);
io.println("${typeof(now)} ${typeof(wrapped)} ${typeof(folded)}");
`)

	const want = "ambiguous overload for M.wrapped\nB B A\n"
	if eval != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", eval, vm, want)
	}
}

func TestMethodOverloads_IntegerLiteralsStillPickTheFewestConversions(t *testing.T) {
	eval, vm := parityOutputs(t, `import io;
class C {
    func mixed(int x, float y): string { return "int"; }
    func mixed(float x, float y): string { return "float"; }
    static func fixed(int x, float y): string { return "int"; }
    static func fixed(float x, float y): string { return "float"; }
}
any c = C();
string r = c.mixed(1, 2);
io.println("${C().mixed(1, 2)} ${r} ${C.fixed(1, 2)}");
`)

	const want = "int int int\n"
	if eval != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", eval, vm, want)
	}
}

func TestMethodOverloads_AmbiguousIntegerLiteralStillConvertsOnBothRuntimes(t *testing.T) {
	eval, vm := parityOutputs(t, `import io;
class C {
    func k(int a): string { return "int"; }
    func k(any a): string { return "any"; }
    func k(float a): string { return "float"; }
    static func s(int a): string { return "int"; }
    static func s(any a): string { return "any"; }
    static func s(float a): string { return "float"; }
}
any c = C();
io.println("${C().k(1)} ${c.k(1)} ${C.s(1)}");
int n = 1;
try { io.println(c.k(n)); } catch (Error e) { io.println(e.message); }
`)

	const want = "float float float\nambiguous overload for C.k\n"
	if eval != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", eval, vm, want)
	}
}

func TestReturnChoice_AcceptsImportedTypesNamedLikeBuiltInTypes(t *testing.T) {
	modules := map[string]string{"names.gb": `module names;
export class Range { func id(): string { return "Range"; } }
export class List extends Range { func id(): string { return "List"; } }
export class Callable { func id(): string { return "Callable"; } }
`}
	eval, vm := parityModuleOutputs(t, modules, `import io;
from names import Range, List, Callable;
class M {
    func k(int a): Callable { return Callable(); }
    func k(int a): List { return List(); }
}
func f(int a): List { return List(); }
func f(string a): Callable { return Callable(); }
any one = 1;
any text = "x";
Range method = M().k(1); Callable other = M().k(1);
Range function = f(one); Callable last = f(text);
Int number = 3;
io.println("${method.id()} ${other.id()} ${function.id()} ${last.id()} ${number}");
`)

	const want = "List Callable List Callable 3\n"
	if eval != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", eval, vm, want)
	}
}

func TestConstructorTie_ConvertsAnIntegerLiteralOnBothRuntimes(t *testing.T) {
	eval, vm := parityOutputs(t, `import io;
class C {
    string s;
    func C(any a) { this.s = "any"; }
    func C(float a) { this.s = "float"; }
    func C(?int a) { this.s = "int"; }
}
class D extends C { func D() { parent(7); } }
int n = 7;
io.println(C(7).s);
io.println(D().s);
try { io.println(C(n).s); } catch (Error e) { io.println(e.message); }
`)

	const want = "float\nfloat\nambiguous overload for C\n"
	if eval != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", eval, vm, want)
	}
}
