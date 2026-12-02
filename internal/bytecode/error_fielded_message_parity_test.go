package bytecode_test

import "testing"

func TestParityFieldedErrorClassTakesMessage(t *testing.T) {
	source := `import io;
func label(any e): string { return "${typeof(e)} [${e.message}]"; }
class F1 extends Error { int c = 1; }
class F2 extends F1 {}
class F3 extends Error { int c = 2; func F3() { parent("from ctor"); } }
class F4 extends F3 { int d = 4; }
io.println([label(F1()), label(F1("m")), label(F1(message: "n")), F1("m").c]);
io.println([label(F2("m2")), label(F2(message: "n2")), F2("m2").c]);
io.println([label(F4()), label(F4("over")), label(F4(message: "named")), F4("x").c, F4("x").d]);
any cls = F2;
io.println(label(cls("value")));
let args = ["spread"];
io.println(label(F4(...args)));
try { throw F2("thrown"); } catch (F1 e) { io.println("${label(e)} ${e.c}"); }
try { cls("a", "b"); } catch (RuntimeError e) { io.println(e.message); }
`
	want := "[\"F1 []\", \"F1 [m]\", \"F1 [n]\", 1]\n" +
		"[\"F2 [m2]\", \"F2 [n2]\", 1]\n" +
		"[\"F4 [from ctor]\", \"F4 [over]\", \"F4 [named]\", 2, 4]\n" +
		"F2 [value]\n" +
		"F4 [spread]\n" +
		"F2 [thrown] 1\n" +
		"F2 expects zero or one argument\n"
	ev, vm := parityOutputs(t, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityFieldedErrorClassTakesMessageAcrossModules(t *testing.T) {
	donor := `module efmdonor;
export class Coded extends Error { int code = 5; }
export class CodedChild extends Coded { string tag = "t"; }
`
	main := `import io;
import efmdonor;
class Local extends efmdonor.CodedChild { int extra = 1; }
func label(any e): string { return "${typeof(e)} [${e.message}] ${e.code}"; }
io.println(label(efmdonor.Coded("p")));
io.println(label(efmdonor.CodedChild(message: "n")));
io.println(label(Local("l")));
io.println(label(Local(message: "ln")));
any cls = efmdonor.CodedChild;
io.println(label(cls("v")));
try { throw Local("thrown"); } catch (efmdonor.Coded e) { io.println("${label(e)} ${e.tag} ${e.extra}"); }
`
	want := "Coded [p] 5\n" +
		"CodedChild [n] 5\n" +
		"Local [l] 5\n" +
		"Local [ln] 5\n" +
		"CodedChild [v] 5\n" +
		"Local [thrown] 5 t 1\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"efmdonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
