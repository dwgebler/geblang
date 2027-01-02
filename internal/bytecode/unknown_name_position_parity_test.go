package bytecode_test

import (
	"bytes"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestUnknownName_ErrorPointsAtTheNameParity(t *testing.T) {
	cases := map[string]struct{ source, want string }{
		"in a declaration":   {"let a = body;\n", "line 1:9: unknown name 'body'"},
		"deep in a call":     {"import io;\nio.println(1 + [2, body][0]);\n", "line 2:20: unknown name 'body'"},
		"on a later line":    {"let a = [\n    1,\n    body,\n];\n", "line 3:5: unknown name 'body'"},
		"in a function":      {"func f(): int {\n    return body;\n}\n", "line 2:12: unknown name 'body'"},
		"in a method":        {"class A {\n    func f(): int { return 1 + body; }\n}\n", "line 2:32: unknown name 'body'"},
		"assigned":           {"body = 1;\n", "line 1:1: unknown name 'body'"},
		"incremented":        {"  body++;\n", "line 1:3: unknown name 'body'"},
		"read through .type": {"let a = body.type;\n", "line 1:9: unknown name 'body'"},
		"in a string":        {"let a = 1;\nlet b = \"x ${a} ${body}\";\n", "line 2:19: unknown name 'body'"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			p := parser.New(lexer.New(tc.source))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatalf("parse errors: %v", p.Errors())
			}

			// Act
			_, evErr := evaluator.New(&bytes.Buffer{}).Eval(program)
			_, vmErr := bytecode.Compile(program, []byte(tc.source), "parity")

			// Assert
			if evErr == nil || vmErr == nil || evErr.Error() != tc.want || vmErr.Error() != tc.want {
				t.Fatalf("evaluator %v\nVM        %v\nwant      %s", evErr, vmErr, tc.want)
			}
		})
	}
}
