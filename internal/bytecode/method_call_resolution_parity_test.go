package bytecode_test

import (
	"bytes"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const guardedMethodSource = `import io;

func plusTen(any next): any { return (int x) => next(x) + 10; }

interface Named {
    func tag(): string { return "default-tag"; }
}

export class Base implements Named {
    int v;

    func Base(int v) { this.v = v; }

    func step(int x): int { return this.v + x; }

    func run(int n): int {
        int total = 0;
        for (int i = 0; i < n; i++) {
            total = total + this.step(1);
        }
        return total;
    }

    func name(): string { return "base"; }

    func label(): string { return "L"; }

    func describe(): string { return this.name() + ":" + this.label() + ":" + this.tag(); }

    func scale(float f): float { return f * 2.0f; }

    func pick(int x): string { return "int"; }

    func pick(string s): string { return "string"; }

    @plusTen
    func boosted(int x): int { return x; }

    async func later(int x): int { return x + 100; }

    func counted(int n): any {
        for (int i = 0; i < n; i++) {
            yield i;
        }
    }

    func __call(string n, list<any> args): any { return "magic:" + n; }
}

class Child extends Base {
    func Child(int v) { parent(v); }

    func step(int x): int { return this.v * 10 + x; }

    func name(): string { return "child"; }

    func tag(): string { return "child-tag"; }

    func boosted(int x): int { return x + 1; }
}

class Leaf extends Child {
    func Leaf(int v) { parent(v); }

    func label(): string { return "leaf"; }
}

func drain(any g): string {
    list<any> out = [];
    for (x in g) {
        out.push(x);
    }
    return "${out}";
}

func useBase(Base b): string {
    return "${b.step(2)} ${b.name()} ${b.label()} ${b.describe()} ${b.scale(2)} ${b.boosted(1)}";
}

Base b = Base(1);
Child c = Child(2);
Leaf l = Leaf(3);
io.println(b.run(3));
io.println(c.run(3));
io.println(l.run(3));
io.println(useBase(b));
io.println(useBase(c));
io.println(useBase(l));
io.println(l.label());
io.println(l.name());
any s = "x";
io.println(b.pick(s));
io.println(b.pick(1));
io.println(await b.later(1));
io.println(drain(b.counted(3)));
io.println(b.missing(1));
?Base nothing = null;
try {
    nothing.step(1);
} catch (RuntimeError e) {
    io.println(e.message);
}
try {
    any wrong = "w";
    b.step(wrong);
} catch (TypeError e) {
    io.println(e.message);
}
`

func TestParityGuardedMethodCalls(t *testing.T) {
	ev, vm := parityOutputs(t, guardedMethodSource)
	want := "6\n63\n93\n3 base L base:L:default-tag 4 11\n22 child L child:L:child-tag 4 2\n32 child leaf child:leaf:child-tag 4 2\nleaf\nchild\nstring\nint\n101\n[0, 1, 2]\nmagic:missing\ncannot call method step on null\nBase.step expects int for parameter 'x', got string\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
	if ops := compiledOps(t, guardedMethodSource); ops[bytecode.OpCallGuardedMethod] == 0 {
		t.Fatalf("expected guarded method calls, got %v", ops)
	}
}

func TestParityGuardedMethodUncaughtTrace(t *testing.T) {
	source := `export class P {
    func get(int x): int { return x; }
    func viaThis(any v): int { return this.get(v); }
}
func run(any v): int {
    P p = P();
    return p.viaThis(v);
}
run("bad");
`
	ev, vm := decoratorCallErrors(t, source)
	want := "uncaught TypeError: P.get expects int for parameter 'x', got string\n  at P.viaThis (line 3)\n  at run (line 7)\n  at <top level> (line 9)"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestGuardedMethodSitesStayDynamicWhenUnsure(t *testing.T) {
	cases := map[string]string{
		"overloaded":     "export class K { func f(int x): int { return x; } func f(string s): int { return 0; } }\nK k = K();\nk.f(1);\n",
		"decorated":      "func d(any n): any { return n; }\nexport class K { @d func f(int x): int { return x; } }\nK k = K();\nk.f(1);\n",
		"async":          "export class K { async func f(int x): int { return x; } }\nK k = K();\nk.f(1);\n",
		"generator":      "export class K { func f(int x): any { yield x; } }\nK k = K();\nk.f(1);\n",
		"generic":        "export class K<T> { func f(int x): int { return x; } }\nK<int> k = K<int>();\nk.f(1);\n",
		"genericParent":  "class B<T> { func f(int x): int { return x; } }\nexport class K extends B<int> {}\nK k = K();\nk.f(1);\n",
		"classDecorated": "func d(any c): any { return c; }\n@d\nexport class K { func f(int x): int { return x; } }\nK k = K();\nk.f(1);\n",
		"floatLiteral":   "export class K { func f(float x): float { return x; } }\nK k = K();\nk.f(1);\n",
		"typeArgs":       "export class K { func f<T>(T x): any { return x; } }\nK k = K();\nk.f<int>(1);\n",
		"missing":        "export class K { func __call(string n, list<any> a): any { return n; } }\nK k = K();\nk.f(1);\n",
	}
	for name, source := range cases {
		if ops := compiledOps(t, source); ops[bytecode.OpCallGuardedMethod] != 0 {
			t.Errorf("%s: unexpected guarded method call", name)
		}
	}
	plain := "export class K { func f(int x): int { return x; } }\nK k = K();\nk.f(1);\n"
	if ops := compiledOps(t, plain); ops[bytecode.OpCallGuardedMethod] != 1 {
		t.Fatalf("plain exported method call not guarded: %v", ops)
	}
}

func TestGuardedMethodSeesMethodsDeclaredLater(t *testing.T) {
	source := `import io;

export class A {
    func run(): string { return this.who(); }
    func who(): string { return "A"; }
}

func show(A a): string { return a.who(); }

class B extends A {
    func who(): string { return "B"; }
}

io.println(show(B()));
io.println(B().run());
io.println(A().run());
`
	ev, vm := parityOutputs(t, source)
	want := "B\nB\nA\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestParityGuardedCallsAcrossModules(t *testing.T) {
	modules := map[string]string{
		"resolve_donor.gb": `module resolve_donor;

export class Shape {
    func area(): int { return 1; }
    func report(): string { return "area=" + (this.area() as string); }
    static func unit(int x): int { return x; }
}

export func measure(Shape s): int { return s.area(); }

export class Square extends Shape {
    int side;
    func Square(int side) { this.side = side; }
    func area(): int { return this.side * this.side; }
}
`,
	}
	ev, vm := parityModuleOutputs(t, modules, `import io;
import resolve_donor;

class Circle extends resolve_donor.Shape {
    func area(): int { return 3; }
}

class Big extends resolve_donor.Square {
    func Big() { parent(10); }
}

io.println(resolve_donor.measure(resolve_donor.Shape()));
io.println(resolve_donor.measure(Circle()));
io.println(resolve_donor.measure(Big()));
io.println(Circle().report());
io.println(Big().report());
io.println(resolve_donor.Shape().report());
io.println(resolve_donor.Shape.unit(7));
io.println(Circle.unit(8));
`)
	want := "1\n3\n100\narea=3\narea=100\narea=1\n7\n8\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestGuardedCallsFromCachedChunk(t *testing.T) {
	ops := compiledOps(t, guardedMethodSource)
	p := parser.New(lexer.New(guardedMethodSource))
	program := p.ParseProgram()
	chunk, err := bytecode.Compile(program, []byte(guardedMethodSource), "resolution")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	encoded, err := bytecode.Encode(chunk)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := bytecode.Decode(encoded)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	decodedOps := map[bytecode.Op]int{}
	for _, instruction := range decoded.Instructions {
		decodedOps[instruction.Op]++
	}
	if decodedOps[bytecode.OpCallGuardedMethod] != ops[bytecode.OpCallGuardedMethod] {
		t.Fatalf("decoded chunk lost guarded calls: %d vs %d", decodedOps[bytecode.OpCallGuardedMethod], ops[bytecode.OpCallGuardedMethod])
	}
	var out bytes.Buffer
	if err := bytecode.NewVM(decoded, &out).Run(); err != nil {
		t.Fatalf("vm error: %v", err)
	}
	ev, _ := parityOutputs(t, guardedMethodSource)
	if out.String() != ev {
		t.Fatalf("decoded vm %q, evaluator %q", out.String(), ev)
	}
}
