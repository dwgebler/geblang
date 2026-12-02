package bytecode_test

import (
	"bytes"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
)

func TestDecoratorArgs_NonLiteralRejectedInEveryPositionOnBothBackends(t *testing.T) {
	const head = "import io;\nfunc boom(): int { return 3; }\nlet xs = [1, 2, 3, 4];\n"
	const tail = "decorator @meta: unsupported decorator argument expression "
	const rule = "; arguments must be literals, literal collections, types or functions"
	cases := []struct {
		name, body, want string
	}{
		{"class", "@meta(boom())\nclass A {}\n", "line 4:7: " + tail + "boom()" + rule},
		{"method", "class A {\n    @meta(boom())\n    func m(): void {}\n}\n", "line 5:11: " + tail + "boom()" + rule},
		{"static method", "class A {\n    @meta(boom())\n    static func m(): void {}\n}\n", "line 5:11: " + tail + "boom()" + rule},
		{"field", "class A {\n    @meta(xs[3]) int x = 1;\n}\n", "line 5:11: " + tail + "xs[3]" + rule},
		{"static field", "class A {\n    @meta(boom()) static int x = 1;\n}\n", "line 5:11: " + tail + "boom()" + rule},
		{"function parameter", "func f(@meta(boom()) int x): void {}\n", "line 4:14: " + tail + "boom()" + rule},
		{"method parameter", "class A {\n    func m(@meta(boom()) int x): void {}\n}\n", "line 5:18: " + tail + "boom()" + rule},
		{"constructor parameter", "class A {\n    func A(@meta(boom()) int x) {}\n}\n", "line 5:18: " + tail + "boom()" + rule},
		{"lambda parameter", "let g = func(@meta(boom()) int x): int { return x; };\n", "line 4:20: " + tail + "boom()" + rule},
		{"interface parameter", "interface I {\n    func m(@meta(boom()) int x): void;\n}\n", "line 5:18: " + tail + "boom()" + rule},
		{"destructor", "class A {\n    func A() {}\n    @meta(boom())\n    func ~A() {}\n}\n", "line 6:11: " + tail + "boom()" + rule},
		{"function", "@meta(boom())\nfunc f(): void {}\n", "line 4:7: " + tail + "boom()" + rule},
		{"nested function", "func outer(): void {\n    @meta(boom())\n    func inner(): void {}\n}\n", "line 5:11: " + tail + "boom()" + rule},
		{"arithmetic", "@meta(1 + 2)\nfunc f(): void {}\n", "line 4:7: " + tail + "(1 + 2)" + rule},
		{"interpolated string", "@meta(\"a${xs}\")\nfunc f(): void {}\n", "line 4:7: " + tail + "\"a${xs}\"" + rule},
		{"inside a list", "@meta([1, boom()])\nfunc f(): void {}\n", "line 4:11: " + tail + "boom()" + rule},
		{"dict value", "@meta({\"k\": boom()})\nfunc f(): void {}\n", "line 4:13: " + tail + "boom()" + rule},
		{"named argument", "@meta(k: boom())\nfunc f(): void {}\n", "line 4:10: " + tail + "boom()" + rule},
		{"spread", "@meta(...xs)\nfunc f(): void {}\n", "line 4:10: " + tail + "...xs" + rule},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := head + tc.body + "io.println(\"ran\");\n"
			var evOut bytes.Buffer

			_, evErr := evaluator.New(&evOut).Eval(parseStaticCheckProgram(t, source))
			_, vmErr := bytecode.Compile(parseStaticCheckProgram(t, source), []byte(source), "parity")

			if vmErr == nil || vmErr.Error() != tc.want {
				t.Fatalf("vm: got %v, want %q", vmErr, tc.want)
			}
			if evErr == nil || evErr.Error() != tc.want {
				t.Fatalf("evaluator: got %v, want %q", evErr, tc.want)
			}
			if evOut.Len() != 0 {
				t.Fatalf("evaluator ran before rejecting: %q", evOut.String())
			}
		})
	}
}

func TestDecoratorArgs_LiteralFormsReflectIdenticallyOnBothBackends(t *testing.T) {
	source := `import io;
import reflect;
class User {}
@range(-1, -2.5, -3f, [-4], {"k": -5}, true, null, User, "s")
func f(): void {}
class A {
    @limit(-7) int x = 0;
    @limit(-8) static int s = 0;
}
io.println(reflect.decorators(f)[0]["args"]);
io.println(reflect.fields(A)[0]["decorators"][0]["args"]);
`

	ev, vm := parityOutputs(t, source)

	want := "[-1, -2.5, -3, [-4], {\"k\": -5}, true, null, <class User>, \"s\"]\n[-7]\n"
	if ev != want {
		t.Fatalf("evaluator: got %q, want %q", ev, want)
	}
	if vm != want {
		t.Fatalf("vm: got %q, want %q", vm, want)
	}
}
