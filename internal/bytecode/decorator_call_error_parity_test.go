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

const decoratorCallErrorHelpers = `import io;
func labelled(any v, string label): any { return v; }
func onlyText(string v, int n): any { return v; }
func refuse(any v): any { throw ValueError("refused"); }
`

func decoratorCallErrors(t *testing.T, source string) (string, string) {
	t.Helper()
	program := parser.New(lexer.New(source)).ParseProgram()
	_, evErr := evaluator.New(&bytes.Buffer{}).Eval(program)
	chunk, err := bytecode.Compile(program, []byte(source), "parity")
	if err != nil {
		t.Fatalf("compile error: %v", err)
	}
	vmErr := bytecode.NewVM(chunk, &bytes.Buffer{}).Run()
	if evErr == nil || vmErr == nil {
		t.Fatalf("expected both backends to fail: evaluator %v, vm %v", evErr, vmErr)
	}
	return evErr.Error(), vmErr.Error()
}

func TestParityFieldDecoratorCallErrorsAreUnwrapped(t *testing.T) {
	cases := map[string]string{
		"labelled":    "uncaught RuntimeError: labelled missing argument label\n  at <top level> (line 10)",
		"onlyText(1)": "uncaught TypeError: onlyText expects string for parameter 'v', got int\n  at <top level> (line 10)",
		"refuse":      "uncaught ValueError: refused\n  at refuse (line 4)\n  at <top level> (line 10)",
	}
	for decorator, want := range cases {
		source := decoratorCallErrorHelpers + "class K {\n    @" + decorator + "\n    int n;\n}\nK k = K();\nk.n = 3;\n"
		ev, vm := decoratorCallErrors(t, source)
		if ev != want || vm != want {
			t.Fatalf("@%s: evaluator %q, vm %q, want %q", decorator, ev, vm, want)
		}
	}
}

func TestParityFieldDecoratorErrorFromMethodWrite(t *testing.T) {
	source := decoratorCallErrorHelpers + `class K {
    @labelled
    int n;
    func set(int v): void { this.n = v; }
}
func run(): void { K().set(3); }
run();
`
	ev, vm := decoratorCallErrors(t, source)
	want := "uncaught RuntimeError: labelled missing argument label\n  at K.set (line 8)\n  at run (line 10)\n  at <top level> (line 11)"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityFieldDecoratorErrorFromInitialiser(t *testing.T) {
	cases := map[string]string{
		"labelled":    "uncaught RuntimeError: labelled missing argument label\n  at <top level> (line 9)",
		"onlyText(1)": "uncaught TypeError: onlyText expects string for parameter 'v', got int\n  at <top level> (line 9)",
		"refuse":      "uncaught ValueError: refused\n  at refuse (line 4)\n  at <top level> (line 9)",
	}
	for decorator, want := range cases {
		source := decoratorCallErrorHelpers + "class K {\n    @" + decorator + "\n    int n = 0;\n}\nK k = K();\n"
		ev, vm := decoratorCallErrors(t, source)
		if ev != want || vm != want {
			t.Fatalf("@%s: evaluator %q, vm %q, want %q", decorator, ev, vm, want)
		}
	}
}

func TestParityDeclarationDecoratorMismatchNamesFuncType(t *testing.T) {
	targets := map[string]string{
		"function": "@onlyText(1)\nfunc f(): int { return 1; }\n",
		"method":   "class K {\n    @onlyText(1)\n    func f(): int { return 1; }\n}\n",
		"static":   "class K {\n    @onlyText(1)\n    static func f(): int { return 1; }\n}\n",
	}
	for name, body := range targets {
		ev, vm := decoratorCallErrors(t, decoratorCallErrorHelpers+body)
		if ev != vm || !strings.Contains(ev, "got func(): int\n") {
			t.Fatalf("%s: evaluator %q, vm %q, want matching 'got func(): int'", name, ev, vm)
		}
	}
}
