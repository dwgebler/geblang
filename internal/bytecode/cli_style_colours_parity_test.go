package bytecode_test

import (
	"bytes"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func cliParityOutputs(t *testing.T, source string) (string, string) {
	t.Helper()
	program := parser.New(lexer.New(source)).ParseProgram()
	var evOut bytes.Buffer
	if _, err := evaluator.New(&evOut).Eval(program); err != nil {
		t.Fatalf("evaluator error: %v", err)
	}
	chunk, err := bytecode.Compile(program, []byte(source), "parity")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	var vmOut bytes.Buffer
	machine := bytecode.NewVM(chunk, &vmOut)
	machine.SetStatefulNativeCaller(evaluator.New(&vmOut))
	if err := machine.Run(); err != nil {
		t.Fatalf("vm error: %v", err)
	}
	return evOut.String(), vmOut.String()
}

func TestCliStyle_ColoursAndValidationMatchOnBothBackends(t *testing.T) {
	ev, vm := cliParityOutputs(t, `import io;
import cli;
list<any> specs = [
    {"fg": 196}, {"bg": 21, "bold": true}, {"fg": "#ff8800"}, {"fg": "default", "bg": "default"},
    {"fg": "RED"}, {"bold": false},
    {"fg": 256}, {"fg": "#ff88"}, {"fg": "purple"}, {"fg": true}, {"colour": "red"}, {"bold": "yes"}, {1: true},
];
for (any spec in specs) {
    try {
        io.println(cli.style("X", spec).replace("\e", "ESC"));
    } catch (ValueError err) {
        io.println("ValueError: ${err.message}");
    }
}
`)

	want := `ESC[38;5;196mXESC[0m
ESC[1;48;5;21mXESC[0m
ESC[38;2;255;136;0mXESC[0m
ESC[39;49mXESC[0m
ESC[31mXESC[0m
X
ValueError: cli.style: foreground color 256 is outside the 0-255 palette
ValueError: cli.style: foreground color "#ff88" is not a #rrggbb value
ValueError: cli.style: unknown foreground color "purple"
ValueError: cli.style: foreground color must be a name, a 0-255 palette index or "#rrggbb", got bool
ValueError: cli.style: unknown style option "colour"
ValueError: cli.style: style option "bold" must be a bool, got string
ValueError: cli.style: style option keys must be strings, got int
`
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
