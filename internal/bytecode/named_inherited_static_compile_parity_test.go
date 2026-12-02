package bytecode_test

import "testing"

func TestNamedCallToForeignInheritedStaticCompilesOnBothBackends(t *testing.T) {
	modules := map[string]string{"nicdonor.gb": `module nicdonor;
export class One {
    static func pick(int x): string { return "int"; }
    static func join(int x, string sep = "-"): string { return "${x}${sep}"; }
}
export class Inst { func pick(int x): string { return "inst int"; } }
`}
	source := `import io;
import nicdonor;
class OneOne extends nicdonor.One {
    static func pick(bool flag): string { return "bool"; }
    static func join(bool flag): string { return "flag"; }
}
class Kid extends OneOne {}
class GrandKid extends OneOne { static func pick(string s): string { return "string"; } }
class II extends nicdonor.Inst { func pick(bool flag): string { return "inst bool"; } }
any iv = 1;
any bad = 1.5;
io.println(OneOne.pick(x: iv));
io.println(OneOne.pick(x: 2));
io.println(OneOne.pick(flag: true));
io.println(Kid.pick(x: iv));
io.println(GrandKid.pick(x: iv));
io.println(GrandKid.pick(s: "s"));
io.println(OneOne.join(x: 3));
io.println(OneOne.join(3, sep: "+"));
io.println(OneOne.join(sep: "*", x: iv));
II ii = II();
io.println(ii.pick(x: iv));
io.println(ii.pick(flag: false));
try { io.println(OneOne.pick(x: bad)); } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
try { io.println(Kid.pick(flag: bad)); } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
`
	ev, vm := parityModuleOutputs(t, modules, source)
	want := "int\nint\nbool\nint\nint\nstring\n3-\n3+\n1*\ninst int\ninst bool\n" +
		"RuntimeError: no matching overload for OneOne.pick\n" +
		"RuntimeError: no matching overload for Kid.pick\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
