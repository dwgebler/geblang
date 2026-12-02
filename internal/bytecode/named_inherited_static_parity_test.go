package bytecode_test

import "testing"

func TestNamedInheritedStaticNoMatchOnBothBackends(t *testing.T) {
	modules := map[string]string{"nisdonor.gb": `module nisdonor;
export class One { static func pick(int x): string { return "int"; } }
export class Many {
    static func pick(int x): string { return "int"; }
    static func pick(string x): string { return "string"; }
}
export class Thrower { static func pick(int x): string { throw RuntimeError("boom ${x}"); } }
`}
	source := `import io;
import nisdonor;
class OneOne extends nisdonor.One { static func pick(bool flag): string { return "bool"; } }
class OneMany extends nisdonor.Many { static func pick(bool flag): string { return "bool"; } }
class ManyOne extends nisdonor.One {
    static func pick(bool flag): string { return "bool"; }
    static func pick(list<int> flag): string { return "list"; }
}
class ManyMany extends nisdonor.Many {
    static func pick(bool flag): string { return "bool"; }
    static func pick(list<int> flag): string { return "list"; }
}
class Kid extends OneOne {}
class Throws extends nisdonor.Thrower { static func pick(bool flag): string { return "bool"; } }
class Overrides extends nisdonor.One { static func pick(int x): string { return "local"; } }
func show(func f): void {
    try { io.println(f()); } catch (Error e) { io.println("${typeof(e)}: ${e.message}"); }
}
any bad = 1.5;
any one = 1;
for (any k in [OneOne, OneMany, ManyOne, ManyMany, Kid, Throws, Overrides]) {
    show(func(): any { return k.pick(flag: bad); });
    show(func(): any { return k.pick(x: bad); });
    show(func(): any { return k.pick(...{"flag": bad}); });
    show(func(): any { return k.pick(bad); });
    show(func(): any { return k.pick(...[bad]); });
    show(func(): any { return k.pick(x: one); });
}
show(func(): any { return OneOne.pick(flag: bad); });
show(func(): any { let f = Kid.pick; return f(flag: bad); });
`
	ev, vm := parityModuleOutputs(t, modules, source)
	want := ""
	for _, c := range []struct{ name, x string }{{"OneOne", "int"}, {"OneMany", "int"}, {"ManyOne", "int"}, {"ManyMany", "int"}, {"Kid", "int"}, {"Throws", "RuntimeError: boom 1"}} {
		for i := 0; i < 5; i++ {
			want += "RuntimeError: no matching overload for " + c.name + ".pick\n"
		}
		want += c.x + "\n"
	}
	want += "RuntimeError: no matching overload for Overrides.pick\n" +
		"TypeError: Overrides.pick expects int for parameter 'x', got decimal\n" +
		"RuntimeError: no matching overload for Overrides.pick\n" +
		"TypeError: Overrides.pick expects int for parameter 'x', got decimal\n" +
		"TypeError: Overrides.pick expects int for parameter 'x', got decimal\n" +
		"local\n" +
		"RuntimeError: no matching overload for OneOne.pick\n" +
		"RuntimeError: no matching overload for Kid.pick\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
