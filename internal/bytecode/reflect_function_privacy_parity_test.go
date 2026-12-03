package bytecode_test

import "testing"

func TestParityReflectFunctionKeepsNonExportedPrivate(t *testing.T) {
	donor := `module rfpdonor;
import reflect;
func hidden(): string { return "hidden"; }
func hov(int n): string { return "int"; }
func hov(string s): string { return "string"; }
export func shown(): string { return "shown"; }
export func ov(int n): string { return "int"; }
export func ov(string s): string { return "string"; }
export func found(string name): bool { return reflect.function(name) != null; }
export func literalOwn(): list<bool> { return [reflect.function("hidden") != null, reflect.function("hov") != null, reflect.function("mainHidden") != null]; }
`
	main := `import io;
import reflect;
import rfpdonor;
func mainHidden(): string { return "main"; }
string n = "hidden";
any over = reflect.function("ov");
io.println([reflect.function("hidden"), reflect.function("hov"), reflect.function(n), reflect.function("rfpdonor.hidden")]);
io.println([reflect.function("shown")(), over(1), over("a"), reflect.function("mainHidden")()]);
io.println([rfpdonor.found("hidden"), rfpdonor.found("hov"), rfpdonor.found("mainHidden"), rfpdonor.found("shown")]);
io.println(rfpdonor.literalOwn());
`
	want := "[null, null, null, null]\n" +
		"[\"shown\", \"int\", \"string\", \"main\"]\n" +
		"[true, true, false, true]\n" +
		"[true, true, false]\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"rfpdonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
