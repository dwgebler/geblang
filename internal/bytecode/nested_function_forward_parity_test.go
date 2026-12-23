package bytecode_test

import (
	"bytes"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestParityNestedFunctions_SeeLaterSiblingsInEveryContext(t *testing.T) {
	// Arrange
	source := `import io;

func isEven(int n): bool {
    func even(int k): bool { if (k == 0) { return true; } return odd(k - 1); }
    func odd(int k): bool { if (k == 0) { return false; } return even(k - 1); }
    return even(n);
}

class Walker {
    int depth = 3;
    func run(): list<int> {
        func down(int n): list<int> { if (n == 0) { return []; } return [n].concat(up(n - 1)); }
        func up(int n): list<int> { if (n == 0) { return [0]; } return [n * 10].concat(down(n - 1)); }
        return down(this.depth);
    }
    static func twice(int n): int {
        func one(int k): int { return two(k) + 1; }
        func two(int k): int { return k * 2; }
        return one(n);
    }
}

func captures(): string {
    func first(): string { return second(); }
    string mid = "m";
    func second(): string { return mid + "!"; }
    return first();
}

func inBlocks(): list<string> {
    list<string> out = [];
    for (i in 0..<2) {
        func f(): string { return g() + "${i}"; }
        func g(): string { return "g"; }
        out.push(f());
    }
    int j = 0;
    while (j < 1) {
        func p(): string { return q(); }
        func q(): string { return "q"; }
        out.push(p());
        j++;
    }
    try {
        func r(): string { return s(); }
        func s(): string { return "s"; }
        out.push(r());
    } catch (Error e) {
        out.push("caught");
    }
    if (true) {
        func t(): string { return u(); }
        func u(): string { return "u"; }
        out.push(t());
    }
    return out;
}

func viaLambda(): int {
    callable outerFn = (int n) => {
        func x(int k): int { return y(k) + 1; }
        func y(int k): int { return k * 3; }
        return x(n);
    };
    return outerFn(4);
}

func gen(): list<int> {
    func produce(int n) {
        for (i in 0..<n) { yield step(i); }
    }
    func step(int i): int { return i * i; }
    list<int> out = [];
    for (v in produce(4)) { out.push(v); }
    return out;
}

async func asyncWork(): int {
    async func a1(): int { return await a2() + 1; }
    async func a2(): int { return 41; }
    return await a1();
}

func overloads(): string {
    func caller(): string { return pick(1) + pick("x"); }
    func pick(int n): string { return "i${n}"; }
    func pick(string s): string { return "s${s}"; }
    return caller();
}

func early(): string {
    func a(): string { return b(); }
    try {
        a();
    } catch (RuntimeError e) {
        return e.message;
    }
    func b(): string { return "late"; }
    return "unreachable";
}

func freshPerPass(): list<string> {
    list<callable> saved = [];
    for (i in 0..<3) {
        func show(): string { return label(); }
        func label(): string { return "pass${i}"; }
        saved.push(show);
    }
    return saved.map((callable f) => f());
}

io.println("${isEven(10)} ${isEven(7)}");
io.println(Walker().run());
io.println(Walker.twice(5));
io.println(captures());
io.println(inBlocks());
io.println(viaLambda());
io.println(gen());
io.println(await asyncWork());
io.println(overloads());
io.println(early());
io.println(freshPerPass());
`
	want := "true false\n" +
		"[3, 20, 1, 0]\n" +
		"11\n" +
		"m!\n" +
		"[\"g0\", \"g1\", \"q\", \"s\", \"u\"]\n" +
		"13\n" +
		"[0, 1, 4, 9]\n" +
		"42\n" +
		"i1sx\n" +
		"\"b\" is not declared\n" +
		"[\"pass0\", \"pass1\", \"pass2\"]\n"

	// Act
	eval, vm := parityOutputs(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}

func TestParityNestedFunctions_SameFrameUseBeforeDeclarationIsCompileError(t *testing.T) {
	// Arrange
	cases := []struct{ name, source, want string }{
		{"direct call", "func outer(): int {\n    int r = later(1);\n    func later(int n): int { return n; }\n    return r;\n}\nouter();\n", "line 2:13: \"later\" is used before its declaration"},
		{"shadowed top-level function", "func b(): int { return 1; }\nfunc outer(): int {\n    int r = b();\n    func b(): int { return 2; }\n    return r;\n}\nouter();\n", "line 3:13: \"b\" is used before its declaration"},
		{"nested block", "func outer(): int {\n    if (true) { int r = later(1); }\n    func later(int n): int { return n; }\n    return 0;\n}\nouter();\n", "line 2:25: \"later\" is used before its declaration"},
		{"deferred call", "func outer(): void {\n    defer later();\n    func later(): void {}\n}\nouter();\n", "line 2:11: \"later\" is used before its declaration"},
	}

	for _, tc := range cases {
		program := parser.New(lexer.New(tc.source)).ParseProgram()

		// Act
		_, compileErr := bytecode.Compile(program, []byte(tc.source), "parity")
		_, evalErr := evaluator.New(&bytes.Buffer{}).Eval(program)

		// Assert
		if compileErr == nil || compileErr.Error() != tc.want {
			t.Fatalf("%s: compile error %v, want %q", tc.name, compileErr, tc.want)
		}
		if evalErr == nil || evalErr.Error() != tc.want {
			t.Fatalf("%s: evaluator error %v, want %q", tc.name, evalErr, tc.want)
		}
	}
}
