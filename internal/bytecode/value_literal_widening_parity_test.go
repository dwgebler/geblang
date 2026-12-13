package bytecode_test

import "testing"

const valueLiteralDonor = `module vldonor;
type Real = float;
export func twice(float x): float { return x * 2; }
export func half(decimal x): decimal { return x / 2; }
export func pick(float x): string { return "float ${x}"; }
export func pick(string x): string { return "string ${x}"; }
export func aliased(Real x): Real { return x + 1; }
export async func asyncTwice(float x): float { return x * 2; }
export class Box { static func stat(float x): float { return x * 4; } }
export func apply(any f): any { return f(5); }
export func applyTwo(any f): any { return f(x: 5, s: "z"); }
`

func TestIntLiteralWidensThroughFunctionValuesOnBothBackends(t *testing.T) {
	ev, vm := parityModuleOutputs(t, map[string]string{"vldonor.gb": valueLiteralDonor}, `import io;
import vldonor;
func local(float x): float { return x * 2; }
func localPick(float x): string { return "float ${x}"; }
func localPick(string x): string { return "string ${x}"; }
func localTwo(string s, float x): string { return "${s}${x}"; }
class Loc { static func stat(float x): float { return x * 4; } }
let tw = vldonor.twice;
io.println(tw(3));
io.println(tw(true ? 3 : 4));
let hf = vldonor.half;
io.println(hf(3));
let al = vldonor.aliased;
io.println(al(3));
let pk = vldonor.pick;
io.println(pk(3));
let st = vldonor.Box.stat;
io.println(st(3));
let at = vldonor.asyncTwice;
io.println(at(3).await());
let f = local;
io.println(f(3));
io.println(f(x: 3));
let p = localPick;
io.println(p(3));
io.println(vldonor.apply(local));
io.println(vldonor.apply(localPick));
io.println(vldonor.apply(vldonor.twice));
io.println(vldonor.apply(Loc.stat));
io.println(vldonor.apply(func(float x): float { return x; }));
io.println(vldonor.applyTwo(localTwo));
int n = 3;
io.println(tw(n));
decimal dn = 1.5;
try { tw(dn); } catch (Error e) { io.println(e.message); }
`)
	want := "6\n6\n1.5\n4\nfloat 3\n12\n6\n6\n6\nfloat 3\n10\nfloat 5\n10\n20\n5\nz5\n6\ntwice expects float for parameter 'x', got decimal\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}
