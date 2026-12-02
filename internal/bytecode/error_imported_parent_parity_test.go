package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

var errorImportedParentModules = map[string]string{
	"eipbase.gb": `module eipbase;
import io;
export class Base extends RuntimeError {}
export class WithCtor extends Error { func WithCtor() { io.println("WithCtor()"); parent("base default"); } }
export class WithField extends Error { int code = 9; }
export class Arg extends Error { int code; func Arg(int code, string m) { parent(m); this.code = code; } }
`,
	"eipmid.gb": `module eipmid;
import eipbase;
export class Mid extends eipbase.Base {}
export class MidCtor extends eipbase.WithCtor {}
export class MidField extends eipbase.WithField { string tag = "t"; }
export class MidArg extends eipbase.Arg { func MidArg(string m) { parent(7, m); } }
`,
}

const errorImportedParentMain = `import io;
import errors;
import eipmid;
import eipbase as eb;
from eipmid import MidCtor;
class L1 extends eipmid.Mid {}
class L2 extends L1 {}
class L3 extends MidCtor {}
class L4 extends eb.WithField {}
class L5 extends eipmid.MidField { int extra = 1; }
class L6 extends eipmid.MidArg {}
class L8 extends eb.Base { int n; func L8(int n) { this.n = n; } }
func show(any e) {
    try { throw e; } catch (eipbase.WithField err) {
        io.println("WithField ${typeof(err)} [${err.message}] ${err.code}");
    } catch (eb.Base err) {
        io.println("Base ${typeof(err)} [${err.message}]");
    } catch (RuntimeError err) {
        io.println("RuntimeError ${typeof(err)} [${err.message}]");
    } catch (Error err) {
        io.println("Error ${typeof(err)} [${err.message}]");
    }
}
show(L1());
show(L2("two"));
show(L2(message: "named"));
show(L3());
show(L3("three"));
show(L4());
show(L5());
show(L6());
show(L8(8));
show(eipmid.Mid("home"));
any l2 = L2("x");
io.println([l2 instanceof Error, l2 instanceof RuntimeError, l2 instanceof eipmid.Mid, l2 instanceof eipbase.Base, l2 instanceof L1, l2 instanceof ValueError]);
io.println([errors.is(l2, "Base"), errors.is(l2, "Mid"), errors.is(l2, "RuntimeError"), errors.is(l2, "TypeError"), errors.class(l2)]);
io.println(errors.wrap(l2, "ctx").message);
any l5 = L5();
io.println([l5.code, l5.tag, l5.extra]);
any cls = L2;
show(cls("dyn"));
func thrower() { throw L2("trace"); }
try { thrower(); } catch (Error e) { io.println(e.stackTrace().first().function()); }
`

const errorImportedParentWant = "Base L1 []\n" +
	"Base L2 [two]\n" +
	"Base L2 [named]\n" +
	"WithCtor()\nError L3 [base default]\n" +
	"WithCtor()\nError L3 [three]\n" +
	"WithField L4 [] 9\n" +
	"WithField L5 [] 9\n" +
	"Error L6 []\n" +
	"Base L8 []\n" +
	"Base Mid [home]\n" +
	"[true, true, true, true, true, false]\n" +
	"[true, true, true, false, \"L2\"]\n" +
	"ctx: x\n" +
	"[9, \"t\", 1]\n" +
	"Base L2 [dyn]\n" +
	"thrower\n"

func TestParityErrorClassWithImportedParent(t *testing.T) {
	ev, vm := parityModuleOutputs(t, errorImportedParentModules, errorImportedParentMain)
	if ev != errorImportedParentWant || vm != errorImportedParentWant {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, errorImportedParentWant)
	}
}

func TestParityUncaughtErrorWithImportedParent(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "eipdonor.gb"), []byte("module eipdonor;\nexport class E1 extends Error {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	source := "import eipdonor;\nclass X1 extends eipdonor.E1 {}\nthrow X1(\"boom\");\n"
	_, _, evErr, vmErr := parityModulesDirWithErrors(t, dir, source)
	if evErr == nil || vmErr == nil {
		t.Fatalf("want both backends to fail, evaluator %v, vm %v", evErr, vmErr)
	}
	if evErr.Error() != vmErr.Error() {
		t.Fatalf("evaluator %q, vm %q", evErr.Error(), vmErr.Error())
	}
}
