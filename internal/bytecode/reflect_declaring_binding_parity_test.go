package bytecode_test

import "testing"

func TestParityReflectLookupSkipsBindingBeingDeclared(t *testing.T) {
	donor := `module rdbdonor;
export func ov(int a): int { return a; }
export func ov2(int a): int { return a; }
export func ov3(int a): int { return a; }
export func later(int a): int { return a; }
export func inFn(int a): int { return a; }
export class Hc { }
export class Hd { }
`
	main := `import io;
import reflect;
import rdbdonor;
func readLater(): string {
    try {
        return "${reflect.function("later")}";
    } catch (Error e) {
        return e.message;
    }
}
any ov = reflect.function("ov");
let ov2 = reflect.function("ov2");
const any ov3 = reflect.function("ov3");
any Hc = reflect.class("Hc");
let [ov4, unused] = [reflect.function("ov"), 0];
io.println([ov, ov2, ov3, Hc, ov4]);
io.println(readLater());
any later = 1;
io.println(readLater());
func inner(): list<any> {
    any inFn = reflect.function("inFn");
    any Hd = reflect.class("Hd");
    string n = "inFn";
    return [inFn, Hd, reflect.function(n)];
}
io.println(inner());
any first = reflect.function("second");
any second = 2;
io.println([first, ov(5), reflect.function("ov") == ov]);
`
	want := "[<func ov>, <func ov2>, <func ov3>, <class Hc>, <func ov>]\n" +
		"<func later>\n" +
		"reflect.function \"later\" is int, not function\n" +
		"[<func inFn>, <class Hd>, <func inFn>]\n" +
		"[null, 5, true]\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"rdbdonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
