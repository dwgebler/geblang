package bytecode_test

import "testing"

func TestParityErrorConstructorDoesNotBorrowMessage(t *testing.T) {
	source := `import io;
class E extends Error { func E(string m) {} }
class E2 extends E {}
class E3 extends E { func E3(string m) { parent(m); } }
class E4 extends Error { int code; func E4(string m, int c) { this.code = c; } }
class E5 extends Error { func E5(string m) { parent("fixed"); } }
func label(any e): string { return "${typeof(e)} [${e.message}]"; }
io.println([label(E("seven")), label(E2("two")), label(E3("eight")), label(E4("nine", 1)), label(E5("x"))]);
any c = E;
io.println(label(c("value")));
io.println(label(E(...["spread"])));
try { throw E("thrown"); } catch (E e) { io.println(label(e)); }
`
	want := "[\"E []\", \"E2 [two]\", \"E3 []\", \"E4 []\", \"E5 [fixed]\"]\n" +
		"E []\n" +
		"E []\n" +
		"E []\n"
	ev, vm := parityOutputs(t, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityErrorConstructorDoesNotBorrowMessageAcrossModules(t *testing.T) {
	donor := `module ecmdonor;
export class BE extends Error { func BE(string m) {} }
export class BF extends Error { int code = 1; func BF(string m) { this.code = 2; } }
`
	main := `import io;
import ecmdonor;
class L1 extends ecmdonor.BE {}
class L2 extends ecmdonor.BE { func L2(string m) { parent(m); } }
class L3 extends ecmdonor.BF { func L3(string m) { parent(m); } }
func label(any e): string { return "${typeof(e)} [${e.message}]"; }
io.println([label(ecmdonor.BE("a")), label(L1("b")), label(L2("c")), label(L3("d")), L3("d").code]);
any cb = ecmdonor.BE;
io.println(label(cb("value")));
any cl = L2;
io.println(label(cl("local value")));
`
	want := "[\"BE []\", \"L1 [b]\", \"L2 []\", \"L3 []\", 2]\n" +
		"BE []\n" +
		"L2 []\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"ecmdonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
