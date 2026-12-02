package bytecode_test

import (
	"strings"
	"testing"
)

func TestParityErrorClassRejectsExtraMessageArguments(t *testing.T) {
	source := `import io;
class G1 extends Error {}
class G2 extends Error { func G2() { parent("d"); } }
class G3 extends G2 {}
func probe(any cls, list<any> args) {
    try { any e = cls(...args); io.println("ok [${e.message}]"); } catch (RuntimeError e) { io.println("${typeof(e)}: ${e.message}"); }
}
probe(G1, ["a", "b"]);
probe(G1, ["a"]);
probe(G3, ["a", "b"]);
probe(G3, ["a"]);
any c = G1;
try { c("a", "b"); } catch (RuntimeError e) { io.println(e.message); }
any c3 = G3;
try { c3("a", "b"); } catch (RuntimeError e) { io.println(e.message); }
io.println(c("one").message);
`
	want := "RuntimeError: G1 expects zero or one argument\n" +
		"ok [a]\n" +
		"RuntimeError: G3 expects zero or one argument\n" +
		"ok [a]\n" +
		"G1 expects zero or one argument\n" +
		"G3 expects zero or one argument\n" +
		"one\n"
	ev, vm := parityOutputs(t, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityErrorClassDirectCallWithTwoArguments(t *testing.T) {
	for _, decl := range []string{
		"class G1 extends Error {}",
		"class G0 extends Error { func G0() { parent(\"d\"); } }\nclass G1 extends G0 {}",
	} {
		source := decl + "\nG1(\"a\", \"b\");\n"
		_, _, evErr, vmErr := parityModulesDirWithErrors(t, t.TempDir(), source)
		const want = "G1 expects zero or one argument"
		if evErr == nil || vmErr == nil || !strings.Contains(evErr.Error(), want) || !strings.Contains(vmErr.Error(), want) {
			t.Fatalf("%s: evaluator %v, vm %v, want both to report %q", decl, evErr, vmErr, want)
		}
	}
}
