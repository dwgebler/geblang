package bytecode_test

import (
	"strings"
	"testing"
)

func TestParityErrorMessageMustBeString(t *testing.T) {
	source := `import io;
class G1 extends Error {}
class GF extends Error { int code = 3; }
class GA extends Error { func GA() { io.println("GA()"); parent("anc"); } }
class GB extends GA {}
class GC extends GB { int extra = 1; }
func probe(string label, callable f) {
    try { any e = f(); io.println("${label}: ok [${e.message}]"); } catch (Error e) { io.println("${label}: ${typeof(e)}: ${e.message}"); }
}
any five = 5;
any nothing = null;
any g1 = G1;
any gc = GC;
probe("direct", func(): any { return G1(five); });
probe("value", func(): any { return g1(five); });
probe("spread", func(): any { return G1(...[five]); });
probe("value spread", func(): any { return g1(...[five]); });
probe("dict spread", func(): any { return G1(...{"message": five}); });
probe("named", func(): any { return G1(message: five); });
probe("value named", func(): any { return g1(message: five); });
probe("null", func(): any { return G1(nothing); });
probe("list", func(): any { return G1(["a"]); });
probe("fields", func(): any { return GF(five); });
probe("fields named", func(): any { return GF(message: five); });
probe("ancestor", func(): any { return GB(five); });
probe("ancestor fields value", func(): any { return gc(five); });
probe("ancestor named", func(): any { return GC(message: five); });
probe("builtin", func(): any { return RuntimeError(five); });
probe("string", func(): any { return GC("fine"); });
probe("none", func(): any { return GC(); });
`
	want := "direct: RuntimeError: G1 message must be string\n" +
		"value: RuntimeError: G1 message must be string\n" +
		"spread: RuntimeError: G1 message must be string\n" +
		"value spread: RuntimeError: G1 message must be string\n" +
		"dict spread: RuntimeError: G1 message must be string\n" +
		"named: RuntimeError: G1 message must be string\n" +
		"value named: RuntimeError: G1 message must be string\n" +
		"null: RuntimeError: G1 message must be string\n" +
		"list: RuntimeError: G1 message must be string\n" +
		"fields: RuntimeError: GF message must be string\n" +
		"fields named: RuntimeError: GF message must be string\n" +
		"ancestor: RuntimeError: GB message must be string\n" +
		"ancestor fields value: RuntimeError: GC message must be string\n" +
		"ancestor named: RuntimeError: GC message must be string\n" +
		"builtin: RuntimeError: RuntimeError message must be string\n" +
		"GA()\nstring: ok [fine]\n" +
		"GA()\nnone: ok [anc]\n"
	ev, vm := parityOutputs(t, source)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityErrorMessageMustBeStringAcrossModules(t *testing.T) {
	donor := `module emtdonor;
export class Base extends RuntimeError {}
export class Fielded extends Error { int code = 9; }
export func build(any cls, any message): any { return cls(message); }
export func buildNamed(any cls, any message): any { return cls(message: message); }
`
	main := `import io;
import emtdonor;
from emtdonor import Fielded;
class Local extends emtdonor.Base {}
class LocalField extends Fielded { int extra = 1; }
func probe(string label, callable f) {
    try { any e = f(); io.println("${label}: ok [${e.message}]"); } catch (Error e) { io.println("${label}: ${typeof(e)}: ${e.message}"); }
}
any five = 5;
any base = emtdonor.Base;
probe("imported", func(): any { return emtdonor.Base(five); });
probe("imported named", func(): any { return emtdonor.Base(message: five); });
probe("imported value", func(): any { return base(five); });
probe("from import", func(): any { return Fielded(five); });
probe("local child", func(): any { return Local(five); });
probe("local child named", func(): any { return Local(message: five); });
probe("local fielded", func(): any { return LocalField(five); });
probe("built there", func(): any { return emtdonor.build(Local, five); });
probe("built there named", func(): any { return emtdonor.buildNamed(LocalField, five); });
probe("built there ok", func(): any { return emtdonor.build(Local, "fine"); });
`
	want := "imported: RuntimeError: Base message must be string\n" +
		"imported named: RuntimeError: Base message must be string\n" +
		"imported value: RuntimeError: Base message must be string\n" +
		"from import: RuntimeError: Fielded message must be string\n" +
		"local child: RuntimeError: Local message must be string\n" +
		"local child named: RuntimeError: Local message must be string\n" +
		"local fielded: RuntimeError: LocalField message must be string\n" +
		"built there: RuntimeError: Local message must be string\n" +
		"built there named: RuntimeError: LocalField message must be string\n" +
		"built there ok: ok [fine]\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"emtdonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityErrorMessageMustBeStringUncaught(t *testing.T) {
	source := "class G1 extends Error {}\nany five = 5;\nthrow G1(five);\n"
	_, _, evErr, vmErr := parityModulesDirWithErrors(t, t.TempDir(), source)
	if evErr == nil || vmErr == nil || evErr.Error() != vmErr.Error() || !strings.Contains(evErr.Error(), "G1 message must be string") {
		t.Fatalf("evaluator %v, vm %v", evErr, vmErr)
	}
}

func TestParityErrorMessageLiteralRejectedStatically(t *testing.T) {
	for _, source := range []string{
		"class G1 extends Error {}\nG1(5);\n",
		"class G1 extends Error {}\nclass G2 extends G1 {}\nG2(message: 1.5);\n",
		"RuntimeError(true);\n",
		"class G1 extends Error {}\nG1(null);\n",
	} {
		_, _, evErr, vmErr := parityModulesDirWithErrors(t, t.TempDir(), source)
		if evErr == nil || vmErr == nil || !strings.Contains(evErr.Error(), "message must be string") || !strings.Contains(vmErr.Error(), "message must be string") {
			t.Fatalf("%q: evaluator %v, vm %v", source, evErr, vmErr)
		}
	}
}
