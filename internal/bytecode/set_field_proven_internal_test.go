package bytecode

import (
	"testing"

	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/runtime"
)

func TestSetFieldProvenOperands(t *testing.T) {
	source := `class Box {
    int n;
    ?string label;
    float ratio;
    Box other;
    func Box(int n, ?int maybe, int|string either, any loose, string text, int whole) {
        this.n = n;
        this.n = maybe;
        this.n = either;
        this.n = loose;
        this.n = 4;
        this.label = text;
        this.ratio = whole;
        this.other = this;
    }
}
`
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := Compile(program, []byte(source), "proven")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	var got []int64
	for _, instruction := range chunk.Instructions {
		if instruction.Op != OpSetField {
			continue
		}
		mode := int64(0)
		if len(instruction.Operands) > 1 {
			mode = instruction.Operands[1]
		}
		got = append(got, mode)
		if name, ok := chunk.Constants[instruction.Operands[0]].(runtime.String); !ok || name.Value == "" {
			t.Fatalf("operand 0 is not a field name: %v", chunk.Constants[instruction.Operands[0]])
		}
	}
	want := []int64{2, 0, 0, 0, setFieldIntLiteral, 3, 0, 0}
	if len(got) != len(want) {
		t.Fatalf("set field modes = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("set field modes = %v, want %v", got, want)
		}
	}
}
