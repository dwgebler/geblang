package bytecode_test

import (
	"bytes"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestParityTopLevelBlockFunctions_AreBlockLocalAndSeeLaterSiblings(t *testing.T) {
	// Arrange
	source := `import io;

func b(int n): int { return n; }
list<func(): string> saved = [];
if (true) {
    string tag = "T";
    func a(int n): int { return b(n) + 1; }
    func b(int n): int { return n + 10; }
    func fact(int n): int { return n <= 1 ? 1 : n * fact(n - 1); }
    func label(): string { return tag + "${fact(4)}"; }
    saved.push(label);
    @memoize
    func sq(int n): int { return n * n; }
    func gen(): generator<int> { yield 1; yield 2; }
    async func later(): int { return 7; }
    func outer(): string {
        func inner(): string { return deeper(); }
        func deeper(): string { return "deep"; }
        return inner();
    }
    io.println("${a(0)} ${sq(5)} ${await later()} ${outer()}");
    for (v in gen()) { io.println(v); }
    tag = "U";
}
io.println(b(1));
io.println(saved[0]());
for (i in 0..<2) {
    func f(): string { return g() + "${i}"; }
    func g(): string { return "g"; }
    io.println(f());
}
int j = 0;
while (j < 1) {
    func p(): string { return q(); }
    func q(): string { return "q"; }
    io.println(p());
    j++;
}
if (false) {
} else {
    func e1(): string { return e2(); }
    func e2(): string { return "else"; }
    io.println(e1());
}
try {
    throw ValueError("x");
} catch (ValueError e) {
    func c1(): string { return c2(e.message); }
    func c2(string m): string { return "caught ${m}"; }
    io.println(c1());
} finally {
    func z1(): string { return z2(); }
    try {
        z1();
    } catch (RuntimeError e) {
        io.println(e.message);
    }
    func z2(): string { return "finally"; }
    io.println(z1());
}
if (true) {
    func early(): int { return b(1); }
    try {
        early();
    } catch (RuntimeError e) {
        io.println(e.message);
    }
    func b(int n): int { return n + 100; }
    io.println(early());
}
`
	want := "11 25 7 deep\n1\n2\n1\nU24\ng0\ng1\nq\nelse\ncaught x\n\"z2\" is not declared\nfinally\n\"b\" is not declared\n101\n"

	// Act
	eval, vm := parityOutputs(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}

func TestParityTopLevelBlockFunctions_NotVisibleAfterTheBlock(t *testing.T) {
	// Arrange
	cases := []struct{ name, source, want string }{
		{"after if", "if (true) {\n    func a(int n): int { return n; }\n}\na(1);\n", "line 4:1: unknown bytecode function a"},
		{"after for", "for (i in 0..<1) {\n    func a(): int { return 1; }\n}\na();\n", "line 4:1: unknown bytecode function a"},
		{"used before declaration", "func later(int n): int { return n; }\nwhile (true) {\n    int r = later(1);\n    func later(int n): int { return n + 1; }\n    break;\n}\n", "line 3:13: \"later\" is used before its declaration"},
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
