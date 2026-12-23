package bytecode_test

import (
	"bytes"
	"strings"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestTypeSelector_UndeclaredName_IsACompileErrorParity(t *testing.T) {
	cases := map[string]string{
		"top level":   "import io;\nio.println(\"${nosuch.type}\");\n",
		"in function": "import io;\nfunc f(): string { return \"${nosuch.type}\"; }\nio.println(\"start\");\n",
		"Type name":   "import io;\nio.println(\"${Type.type}\");\n",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			// Arrange
			p := parser.New(lexer.New(src))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatalf("parse errors: %v", p.Errors())
			}

			// Act
			var out bytes.Buffer
			_, evErr := evaluator.New(&out).Eval(program)
			_, vmErr := bytecode.Compile(program, []byte(src), "parity")

			// Assert
			if evErr == nil || vmErr == nil || !strings.Contains(evErr.Error(), "unknown bytecode name") || evErr.Error() != vmErr.Error() || out.Len() != 0 {
				t.Fatalf("evaluator %v (output %q), compile %v", evErr, out.String(), vmErr)
			}
		})
	}
}

func TestTypeSelector_DeclaredBareNames_KeepTheirTypeParity(t *testing.T) {
	// Arrange
	src := `import io;
class User {}
interface Shape {}
enum Color { Red }
type Num = int;
func g<T>(): string { return "${T.type}"; }
io.println("${User.type} ${Shape.type} ${Color.type} ${Num.type} ${int.type} ${TypeError.type} ${list.type} ${g<int>()}");
`
	want := "User Shape Color int int TypeError list int\n"

	// Act
	ev, vm := parityOutputs(t, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
