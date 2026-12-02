package bytecode_test

import (
	"bytes"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

// The evaluator must not rewrite class declarations: a program it ran compiles exactly as a fresh parse.
func TestEvaluatorLeavesClassDeclarationsUntouched(t *testing.T) {
	src := `import io;
interface Holder<T> {
    string label;
    func hold(any v): any { return v as T; }
}
class IntH implements Holder<int> {}
io.println(IntH().hold(5));
`
	p := parser.New(lexer.New(src))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	var evOut bytes.Buffer
	if _, err := evaluator.New(&evOut).Eval(program); err != nil {
		t.Fatalf("evaluator error: %v", err)
	}
	chunk, err := bytecode.Compile(program, []byte(src), "parity")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	for _, fn := range chunk.Functions {
		if fn.Name == "IntH.hold" && fn.DefaultOwner != "Holder" {
			t.Fatalf("IntH.hold compiled as an own method after evaluation (owner %q)", fn.DefaultOwner)
		}
	}
	for _, class := range chunk.Classes {
		if class.Name == "IntH" && len(class.FieldNames) != 1 {
			t.Fatalf("IntH fields %v, want the one inherited field", class.FieldNames)
		}
	}
}
