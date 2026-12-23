package bytecode_test

import (
	"strings"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/semantic"
)

func TestParityNestedFunctionShadowingTopLevel_UsesOwnSignature(t *testing.T) {
	// Arrange
	huge := "1" + strings.Repeat("0", 400)
	source := strings.ReplaceAll(`
import io;

func b(string s): int { return 1; }
func pick(): int { return 0; }
func f(float x): string { return "top"; }
func cb(func(int): int fn): int { return fn(1); }

func before(): int {
    func b(int n): int { return n; }
    return b(5);
}

func after(): int {
    func a(): int { return b(6); }
    func b(int n): int { return n; }
    return a();
}

func arity(): int {
    func pick(int x, int y): int { return x + y; }
    return pick(1, 2);
}

func retType(): string {
    func b(int n): string { return "s${n}"; }
    string s = b(7);
    return s;
}

func branch(bool c): int {
    func b(int n): int { return n * 2; }
    return b(c ? 4 : 5);
}

func bigLiteral(): string {
    func f(int x): string { return "nested ${x}"; }
    return f(HUGE);
}

func arrow(): int {
    func cb(func(string): int fn): int { return fn("abc"); }
    return cb((s) => s.length());
}

func g(): int { return 1; }
func ident<T>(T x): T { return x; }

func retOnly(): string {
    func g(): string { return "nested g"; }
    string s = g();
    return s;
}

func generic(): string {
    func ident(string x, string y): string { return x + y; }
    return ident("a", "b");
}

class Holder {
    func run(): int {
        func b(int n): int { return n + 100; }
        return b(1);
    }
}

io.println(before());
io.println(after());
io.println(arity());
io.println(retType());
io.println(branch(true));
io.println(bigLiteral());
io.println(arrow());
io.println(Holder().run());
io.println(retOnly());
io.println(generic());
io.println(ident<int>(5));
io.println(b("x"));
`, "HUGE", huge)
	program := parser.New(lexer.New(source)).ParseProgram()

	// Act
	diags := semantic.New().Analyze(program)
	eval, vm := parityOutputs(t, source)

	// Assert
	for _, d := range diags {
		if d.Severity == semantic.SeverityError {
			t.Fatalf("analyzer error: %s", d.Message)
		}
	}
	want := "5\n6\n3\ns7\n8\nnested " + huge + "\n3\n101\nnested g\nab\n5\n1\n"
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
