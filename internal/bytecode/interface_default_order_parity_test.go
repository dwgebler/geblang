package bytecode_test

import (
	"bytes"
	"strings"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

const interfaceDefaultOrderSource = `import io;

interface Named {
    func name(): string { return "named"; }
    func title(): string { return "title"; }
}

interface Sized {
    func size(): int { return 1; }
    func width(): int { return 2; }
    func height(): int { return 3; }
}

interface Coloured extends Named {
    func colour(): string { return "red"; }
    func shade(): string { return "dark"; }
}

class Widget implements Coloured, Sized {}

enum Tone implements Coloured, Sized { Low, High }

Widget w = Widget();
io.println("${w.name()} ${w.title()} ${w.size()} ${w.width()} ${w.height()} ${w.colour()} ${w.shade()}");
io.println("${Tone.Low.colour()} ${Tone.High.height()}");
`

func compileInterfaceDefaultOrder(t *testing.T) ([]byte, []string) {
	t.Helper()
	p := parser.New(lexer.New(interfaceDefaultOrderSource))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(interfaceDefaultOrderSource), "parity")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	encoded, err := bytecode.Encode(chunk)
	if err != nil {
		t.Fatalf("encode error: %v", err)
	}
	var names []string
	for _, fn := range chunk.Functions {
		names = append(names, fn.Name)
	}
	return encoded, names
}

func TestInterfaceDefaultInjectionIsDeterministic(t *testing.T) {
	first, firstNames := compileInterfaceDefaultOrder(t)
	for i := 0; i < 30; i++ {
		again, names := compileInterfaceDefaultOrder(t)
		if !bytes.Equal(first, again) {
			t.Fatalf("compile %d produced different chunk bytes; functions %v vs %v", i, firstNames, names)
		}
	}
	joined := strings.Join(firstNames, ",")
	want := "Widget.colour,Widget.shade,Widget.name,Widget.title,Widget.size,Widget.width,Widget.height,Tone.colour,Tone.shade,Tone.name,Tone.title,Tone.size,Tone.width,Tone.height"
	if !strings.HasSuffix(joined, want) {
		t.Fatalf("injected defaults out of source order: %s", joined)
	}
}

func TestParityInterfaceDefaultOrder(t *testing.T) {
	ev, vm := parityOutputs(t, interfaceDefaultOrderSource)
	if want := "named title 1 2 3 red dark\nred 3\n"; ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
