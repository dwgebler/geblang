package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const staticOverloadReceiverDonor = `module sordonor;

export class Maker {
    static func makeIt(int x): int { return 1; }
    static func makeIt(string x): int { return 2; }
}

export class SubMaker extends Maker {}
`

func TestStaticOverloadMissNamesReceiverParity(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sordonor.gb"), []byte(staticOverloadReceiverDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import reflect;
import sordonor;

class A {
    static func makeIt(int x): int { return 1; }
    static func makeIt(string x): int { return 2; }
}
class B extends A {}
class C extends B {}

func show(string tag, any f): void {
    try { f(); } catch (Error e) { io.println("${tag}: ${e.message}"); }
}
any t = [1];
any kb = B;
show("B", () => B.makeIt(t));
show("C", () => C.makeIt(t));
show("any", () => kb.makeIt(t));
show("value", () => { let f = B.makeIt; return f(t); });
show("reflect B", () => { let f = reflect.staticMethod(B, "makeIt"); return f(t); });
show("reflect C", () => { let f = reflect.staticMethod(C, "makeIt"); return f(t); });
show("reflect A", () => { let f = reflect.staticMethod(A, "makeIt"); return f(t); });
show("foreign", () => sordonor.SubMaker.makeIt(t));
io.println("${B.makeIt(1)} ${reflect.staticMethod(C, "makeIt")("a")}");
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != vm {
		t.Fatalf("static overload misses diverge\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "B: no matching overload for B.makeIt\n" +
		"C: no matching overload for C.makeIt\n" +
		"any: no matching overload for B.makeIt\n" +
		"value: no matching overload for B.makeIt\n" +
		"reflect B: no matching overload for B.makeIt\n" +
		"reflect C: no matching overload for C.makeIt\n" +
		"reflect A: no matching overload for A.makeIt\n" +
		"foreign: no matching overload for SubMaker.makeIt\n" +
		"1 2\n"
	if ev != want {
		t.Fatalf("static overload misses output\ngot:\n%s\nwant:\n%s", ev, want)
	}
}
