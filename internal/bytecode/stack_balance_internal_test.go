package bytecode

import (
	"bytes"
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
)

// stackBalanceCases are statements that must leave the VM operand stack as they found it.
var stackBalanceCases = map[string]string{
	"list destructure":           `[a, b] = [3, 1];`,
	"list destructure from call": `[a, b] = pair();`,
	"multi assign":               `a, b = 3, 1;`,
	"multi assign from list":     `a, b = [3, 1];`,
	"dict destructure":           `{a, b} = {"a": 3, "b": 1};`,
	"untyped destructure":        `[u, v] = [3, 1];`,
	"destructure expression":     `xs = ([a, b] = [3, 1]);`,
	"let destructure":            `if (true) { let [p, q] = [3, 1]; }`,
	"let dict destructure":       `if (true) { let {k} = d; }`,
	"assign":                     `a = 4;`,
	"compound assign":            `a += 2;`,
	"compound assign string":     `s += "x";`,
	"compound index assign":      `xs[0] += 2;`,
	"compound field assign":      `box.n += 2;`,
	"index assign":               `xs[0] = 9;`,
	"dict index assign":          `d["k"] = 9;`,
	"field assign":               `box.n = 9;`,
	"static field assign":        `Box.count = 2;`,
	"increment":                  `a++;`,
	"decrement":                  `a--;`,
	"prefix increment":           `++a;`,
	"field increment":            `box.n++;`,
	"index increment":            `xs[0]++;`,
	"push assign":                `xs = xs.push(1);`,
	"call statement":             `pair();`,
	"method call statement":      `box.bump();`,
	"for-in destructure":         `for (k, val in d) { a = val; }`,
	"for-in list":                `for (e in xs) { a += e; }`,
	"for loop":                   `for (int i = 0; i < 3; i++) { a += i; }`,
	"while loop":                 `while (a < 10) { a++; }`,
	"if":                         `if (a > 0) { a = 1; } else { a = 2; }`,
	"match":                      `match (a) { case 1: a = 2; default: a = 3; }`,
	"try":                        `try { a = 1; } catch (RuntimeError e) { a = 2; }`,
	"closure write":              `if (true) { let w = func(): void { a = 5; [a, b] = [1, 2]; }; w(); }`,
	"global destructure":         `[ga, gb] = [3, 1];`,
	"global compound assign":     `ga += 1;`,
	"global increment":           `ga++;`,
	"break and continue":         `for (e in xs) { if (e > 1) { continue; } break; }`,
	"del":                        `if (true) { let tmp = 1; del tmp; }`,
	"match expression":           `a = match (a) { case 1 => 2; default => 3; };`,
}

const stackBalancePrelude = `import io;
class Box {
    static int count = 0;
    int n = 0;
    func bump(): int { this.n++; return this.n; }
}
func pair(): list<int> { return [3, 1]; }
int ga = 0;
int gb = 0;
`

const stackBalanceLocals = `int a = 0;
int b = 0;
let u = 0;
let v = 0;
string s = "";
list<int> xs = [1, 2];
dict<string, int> d = {"k": 1};
Box box = Box();
`

func runStackBalance(t *testing.T, source string) int {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v\n%s", p.Errors(), source)
	}
	chunk, err := Compile(program, []byte(source), "stack-balance")
	if err != nil {
		t.Fatalf("compile error: %v\n%s", err, source)
	}
	vm := NewVM(chunk, &bytes.Buffer{})
	if err := vm.Run(); err != nil {
		t.Fatalf("vm error: %v\n%s", err, source)
	}
	return len(vm.stack)
}

func TestStatementsLeaveVMStackBalanced(t *testing.T) {
	for name, stmt := range stackBalanceCases {
		t.Run(name, func(t *testing.T) {
			global := stackBalancePrelude + stackBalanceLocals + stmt + "\n" + stmt + "\n"
			if depth := runStackBalance(t, global); depth != 0 {
				t.Fatalf("top level: stack depth %d after run, want 0", depth)
			}
			inFunc := stackBalancePrelude + "func f(): void {\n" + stackBalanceLocals + "for (int i = 0; i < 3; i++) {\n" + stmt + "\n}\n}\nf();\n"
			if depth := runStackBalance(t, inFunc); depth != 0 {
				t.Fatalf("in function: stack depth %d after run, want 0", depth)
			}
		})
	}
}
