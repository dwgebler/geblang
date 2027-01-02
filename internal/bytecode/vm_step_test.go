package bytecode

import (
	"bytes"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const steppedProgram = `import io;
func fib(int n): int { if (n < 2) { return n; } return fib(n - 1) + fib(n - 2); }
func total(list<int> xs): int { int t = 0; for (x in xs) { t += x; } return t; }
func safe(int d): int { try { return 1 % d; } catch (Error e) { return -1; } finally { io.print("f"); } }
int n = 0;
while (n < 3) { n++; }
io.print(fib(10)); io.print(total([1, 2, n])); io.print(safe(0)); io.print(safe(1));
io.print([3, 1, 2].map((int x) => x * n));
`

func TestStep_RunsOneInstructionAtATime(t *testing.T) {
	run := func(stepped bool) (string, int) {
		program := parser.New(lexer.New(steppedProgram)).ParseProgram()
		chunk, err := Compile(program, []byte(steppedProgram), "test")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		vm := NewVM(chunk, &out)
		old := stepEverything
		stepEverything = stepped
		defer func() { stepEverything = old }()
		if err := vm.Run(); err != nil {
			t.Fatal(err)
		}
		return out.String(), vm.nativeState().steps
	}

	plain, _ := run(false)
	stepped, steps := run(true)

	if stepped != plain || plain != "556f-1f0[9, 3, 6]" {
		t.Fatalf("stepped %q, plain %q", stepped, plain)
	}
	// fib(10) alone makes 177 calls of at least four instructions.
	t.Logf("%d steps", steps)
	if steps < 700 {
		t.Fatalf("only %d steps", steps)
	}
}
