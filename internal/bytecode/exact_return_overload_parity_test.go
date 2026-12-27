package bytecode_test

import (
	"strings"
	"testing"
)

func TestTiedOverloadReturningTheExpectedTypeRunsParity(t *testing.T) {
	library := map[string]string{"kinds.gb": `module kinds;
import io;
export class Base {}
export class Sub extends Base {}
export func pick(int a): Base { io.print("base "); return Base(); }
export func pick(int a): Sub { io.print("sub "); return Sub(); }
export func pick(int a): ?Base { io.print("?base "); return Base(); }
export class Host {
    func pick(int a): Base { io.print("base "); return Base(); }
    func pick(int a): Sub { io.print("sub "); return Sub(); }
    func pick(int a): ?Base { io.print("?base "); return Base(); }
}
`}
	const overloads = `PREpick(int a): Base { io.print("base "); return Base(); }
PREpick(int a): Sub { io.print("sub "); return Sub(); }
PREpick(int a): ?Base { io.print("?base "); return Base(); }
`
	const classes = "import io; import kinds; class Base {} class Sub extends Base {}\n"
	functions := strings.ReplaceAll(overloads, "PRE", "func ")
	methods := "class Host { " + functions + strings.ReplaceAll(overloads, "PRE", "static func s") + "}\n"
	const want = "base sub ?base "
	typed := func(call string) string {
		return "Base b = " + call + "; Sub s = " + call + "; ?Base n = " + call + ";"
	}
	imported := func(call string) string {
		return "kinds.Base b = " + call + "; kinds.Sub s = " + call + "; ?kinds.Base n = " + call + ";"
	}
	cases := []struct{ name, program, want string }{
		{"function", classes + functions + typed("pick(1)"), want},
		{"named arguments", classes + functions + typed("pick(a: 1)"), want},
		{"spread", classes + functions + typed("pick(...[1])"), want},
		{"function value", classes + functions + "let q = pick; " + typed("q(1)"), want},
		{"nested function", classes + "func outer(): void { " + functions + typed("pick(1)") + " } outer();", want},
		{"argument from any", classes + functions + "any v = 1; " + typed("pick(v)"), want},
		{"typed argument", classes + functions + "func take(?Base x): void {} func takeSub(Sub x): void {} take(pick(1)); takeSub(pick(1));", "?base sub "},
		{"declared return", classes + functions + "func give(): ?Base { return pick(1); } func giveSub(): Sub { return pick(1); } give(); giveSub();", "?base sub "},
		{"instance method", classes + methods + typed("Host().pick(1)"), want},
		{"static method", classes + methods + typed("Host.spick(1)"), want},
		{"static named arguments", classes + methods + typed("Host.spick(a: 1)"), want},
		{"parent call", classes + methods + "class Child extends Host { func go(): void { " + typed("parent.pick(1)") + " } } Child().go();", want},
		{"inherited method", classes + methods + "class Child extends Host { func pick(string t): string { return t; } } " + typed("Child().pick(1)"), want},
		{"enum method", classes + "enum Suit { Hearts; " + functions + "}\n" + typed("Suit.Hearts.pick(1)"), want},
		{"invoke", classes + "class Call { " + strings.ReplaceAll(functions, "pick", "__invoke") + "}\nCall c = Call(); " + typed("c(1)"), want},
		{"imported function", classes + imported("kinds.pick(1)"), want},
		{"imported class", classes + imported("kinds.Host().pick(1)"), want},
		{"parent imported", classes + "class Child extends kinds.Host { func go(): void { " + imported("parent.pick(1)") + " } } Child().go();", want},
		{"alias of a nullable type", classes + "type Maybe = ?Base;\n" + functions + "Maybe m = pick(1);", "?base "},
		{"scalars", classes + `func size(): int { io.print("int "); return 1; } func size(): ?int { io.print("?int "); return 2; }
int a = size(); ?int b = size(); float c = size();`, "int ?int int "},
		{"collections", classes + `func many(): list<Base> { io.print("bases "); return []; } func many(): list<Sub> { io.print("subs "); return []; } func many(): list<?Base> { io.print("?bases "); return []; }
list<Base> a = many(); list<Sub> b = many(); list<?Base> c = many(); Base[] d = many();`, "bases subs ?bases bases "},
		{"unions", classes + `func either(): Base { io.print("base "); return Base(); } func either(): Base|int { io.print("union "); return 1; }
Base a = either(); int|Base b = either();`, "base union "},
		{"generic class", classes + `class Box<T> { T v; func Box(T v) { this.v = v; } }
func box(): Box<int> { io.print("ints "); return Box(1); } func box(): Box<string> { io.print("strings "); return Box("s"); }
Box<int> a = box(); Box<string> b = box();`, "ints strings "},
		{"declared type before a type parameter", classes + `func same<T>(T v): T { io.print("generic "); return v; } func same(Base v): Base { io.print("base "); return v; }
Base a = same(Base());`, "base "},
		{"async", classes + `async func load(int a): Base { io.print("base "); return Base(); } async func load(int a): ?Base { io.print("?base "); return null; }
Task<Base> a = load(1); await a; Task<?Base> b = load(1); await b;`, "base ?base "},
		{"nullable stays allowed", classes + `func maybe(int a): ?Base { io.print("?base "); return Base(); } func maybe(int a): string { io.print("string "); return ""; }
Base a = maybe(a: 1);`, "?base "},
		{"an argument taken as it is comes first", classes + `func wide(int a): Sub { io.print("int "); return Sub(); } func wide(float a): Base { io.print("float "); return Base(); }
Base a = wide(1);`, "int "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			evaluated, compiled := parityModuleOutputs(t, library, tc.program)
			if evaluated != tc.want {
				t.Errorf("evaluator = %q, want %q", evaluated, tc.want)
			}
			if compiled != tc.want {
				t.Errorf("VM = %q, want %q", compiled, tc.want)
			}
		})
	}
}

func TestOverloadsEquallyCloseToTheExpectedTypeAreAmbiguousParity(t *testing.T) {
	const classes = "import io; class Base {} class Left extends Base {} class Right extends Base {}\n"
	cases := []struct{ name, program string }{
		{"two subclasses", classes + "func pick(int a): Left { return Left(); } func pick(int a): Right { return Right(); }\nany v = 1; try { Base b = pick(v); } catch (Error e) { io.print(e.message); }"},
		{"any", classes + "func pick(int a): Left { return Left(); } func pick(int a): Base { return Base(); }\nany v = 1; try { any b = pick(v); } catch (Error e) { io.print(e.message); }"},
		{"no expected type", classes + "func pick(int a): Left { return Left(); } func pick(int a): ?Left { return Left(); }\nany v = 1; try { pick(v); } catch (Error e) { io.print(e.message); }"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			evaluated, compiled := parityModuleOutputs(t, nil, tc.program)
			if evaluated != "ambiguous overload for pick" || compiled != evaluated {
				t.Errorf("evaluator = %q, VM = %q, want an ambiguous overload on both", evaluated, compiled)
			}
		})
	}
}
