package bytecode_test

import (
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/runtime"
)

const enumDocDonor = `module signals;

/** Traffic signals. */
export enum Signal {
    Stop,
    Go(int)
}

/** Private enum. */
enum Secret {
    Hidden
}

export func secret(): any {
    return Secret.Hidden;
}
`

func TestParityEnumDocAndLocation(t *testing.T) {
	main := "import io;\nimport reflect;\nimport signals as s;\nfrom signals import Signal;\n\n/**\n * Local modes.\n * Second line.\n */\n" + `enum Mode {
    On,
    Off
}

## Line doc.
enum Level: int {
    Low = 1
}

enum Bare { Only }

for (any v in [Mode, Mode.On, Level, Level.Low, Bare, Bare.Only, Signal, Signal.Go(2), s.Signal, s.secret()]) {
    io.println("${reflect.doc(v)} | ${reflect.docs(v)} | ${reflect.location(v)}");
}
`
	ev, vm := parityModuleOutputs(t, map[string]string{"signals.gb": enumDocDonor}, main)
	want := `Local modes.
Second line. | {"body": "Second line.", "lines": ["Local modes.", "Second line."], "summary": "Local modes.", "text": "Local modes.\nSecond line."} | {"column": 1, "line": 10, "module": ""}
Local modes.
Second line. | {"body": "Second line.", "lines": ["Local modes.", "Second line."], "summary": "Local modes.", "text": "Local modes.\nSecond line."} | {"column": 1, "line": 10, "module": ""}
Line doc. | {"body": "", "lines": ["Line doc."], "summary": "Line doc.", "text": "Line doc."} | {"column": 1, "line": 16, "module": ""}
Line doc. | {"body": "", "lines": ["Line doc."], "summary": "Line doc.", "text": "Line doc."} | {"column": 1, "line": 16, "module": ""}
null | null | {"column": 1, "line": 20, "module": ""}
null | null | {"column": 1, "line": 20, "module": ""}
Traffic signals. | {"body": "", "lines": ["Traffic signals."], "summary": "Traffic signals.", "text": "Traffic signals."} | {"column": 8, "line": 4, "module": "signals"}
Traffic signals. | {"body": "", "lines": ["Traffic signals."], "summary": "Traffic signals.", "text": "Traffic signals."} | {"column": 8, "line": 4, "module": "signals"}
Traffic signals. | {"body": "", "lines": ["Traffic signals."], "summary": "Traffic signals.", "text": "Traffic signals."} | {"column": 8, "line": 4, "module": "signals"}
Private enum. | {"body": "", "lines": ["Private enum."], "summary": "Private enum.", "text": "Private enum."} | {"column": 1, "line": 10, "module": "signals"}
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}

func TestEnumDocAndLocationSurviveEncoding(t *testing.T) {
	source := "/** Doc. */\nenum Color { Red }\n"
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	chunk, err := bytecode.Compile(program, []byte(source), "parity")
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	encoded, err := bytecode.Encode(chunk)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	decoded, err := bytecode.Decode(encoded)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, constant := range decoded.Constants {
		if enum, ok := constant.(*runtime.EnumDef); ok {
			if enum.Doc != "Doc." || enum.DefLine != 2 || enum.DefColumn != 1 {
				t.Fatalf("decoded enum doc %q at %d:%d", enum.Doc, enum.DefLine, enum.DefColumn)
			}
			return
		}
	}
	t.Fatal("no enum constant in the decoded chunk")
}
