package bytecode_test

import "testing"

func TestOverloadIsChosenPerCallSiteAndPerCallParity(t *testing.T) {
	const program = `import io;
class Base {} class Sub extends Base {}
func pick(int a): Base { io.print("int "); return Base(); }
func pick(string a): Sub { io.print("string "); return Sub(); }
func pick(float a): Sub { io.print("float "); return Sub(); }
list<any> values = [1, "s", 2.5f, 1];
for (value in values) {
    Base b = pick(value);
    try { Sub s = pick(value); } catch (Error e) { io.print("refused "); }
    pick(value);
}
`
	const want = "int float int string string string float float float int float int "

	evaluator, vm := parityOutputs(t, program)

	if vm != want {
		t.Fatalf("VM printed %q, want %q", vm, want)
	}
	if evaluator != want {
		t.Fatalf("evaluator printed %q, want %q", evaluator, want)
	}
}
