package bytecode_test

import (
	"testing"

	"geblang/internal/bytecode"
)

const staticResolutionSource = `import io;

func doubled(any next): any { return (int x) => next(x) * 2; }

class Ops {
    static func one(int x): int { return x + 1; }
    static func pair(int a, int b = 5): int { return a * b; }
    static func over(int x): string { return "int"; }
    static func over(string s): string { return "string"; }
    @doubled
    static func dec(int x): int { return x; }
    static async func later(int x): int { return x + 100; }
    static func gen(int n): any {
        for (int i = 0; i < n; i++) {
            yield i;
        }
    }
    static func __callStatic(string n, list<any> args): any { return "static-magic:" + n; }
}

class SubOps extends Ops {
    static func two(int x): int { return Ops.one(x) + 1; }
}

func drain(any g): string {
    list<any> out = [];
    for (x in g) {
        out.push(x);
    }
    return "${out}";
}

func early(): int { return Later.make(4); }

io.println(Ops.one(1));
io.println(SubOps.one(2));
io.println(SubOps.two(3));
io.println(Ops.pair(2));
io.println(Ops.pair(2, 3));
io.println(Ops.over("s"));
io.println(Ops.over(1));
io.println(Ops.dec(4));
io.println(await Ops.later(1));
io.println(drain(Ops.gen(2)));
io.println(Ops.nothing(1));
try {
    io.println(early());
} catch (RuntimeError e) {
    io.println(e.message);
}

class Later {
    static func make(int x): int { return x * 3; }
}

io.println(early());
try {
    any wrong = "w";
    Ops.one(wrong);
} catch (TypeError e) {
    io.println(e.message);
}
`

func TestParityResolvedStaticCalls(t *testing.T) {
	ev, vm := parityOutputs(t, staticResolutionSource)
	want := "2\n3\n5\n10\n6\nstring\nint\n8\n101\n[0, 1]\nstatic-magic:nothing\n\"Later\" is not declared\n12\nOps.one expects int for parameter 'x', got string\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
	if ops := compiledOps(t, staticResolutionSource); ops[bytecode.OpCallResolvedStatic] == 0 {
		t.Fatalf("expected resolved static calls, got %v", ops)
	}
}

func TestParityResolvedStaticUncaughtTrace(t *testing.T) {
	source := `class S {
    static func one(int x): int { return x; }
}
func run(any v): int { return S.one(v); }
run("bad");
`
	ev, vm := decoratorCallErrors(t, source)
	want := "uncaught TypeError: S.one expects int for parameter 'x', got string\n  at run (line 4)\n  at <top level> (line 5)"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestResolvedStaticSitesStayDynamicWhenUnsure(t *testing.T) {
	cases := map[string]string{
		"overloaded": "class K { static func f(int x): int { return x; } static func f(string s): int { return 0; } }\nK.f(1);\n",
		"decorated":  "func d(any n): any { return n; }\nclass K { @d static func f(int x): int { return x; } }\nK.f(1);\n",
		"async":      "class K { static async func f(int x): int { return x; } }\nK.f(1);\n",
		"generator":  "class K { static func f(int x): any { yield x; } }\nK.f(1);\n",
		"magic":      "class K { static func __callStatic(string n, list<any> a): any { return n; } }\nK.f(1);\n",
		"variadic":   "class K { static func f(int ...xs): int { return 0; } }\nK.f(1, 2);\n",
		"generic":    "class K<T> { static func f(int x): int { return x; } }\nK.f(1);\n",
	}
	for name, source := range cases {
		if ops := compiledOps(t, source); ops[bytecode.OpCallResolvedStatic] != 0 {
			t.Errorf("%s: unexpected resolved static call", name)
		}
	}
	plain := "class K { static func f(int x): int { return x; } }\nK.f(1);\n"
	if ops := compiledOps(t, plain); ops[bytecode.OpCallResolvedStatic] != 1 {
		t.Fatalf("plain static call not resolved: %v", ops)
	}
}
