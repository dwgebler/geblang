package bytecode_test

import "testing"

func TestParityFunctionValueEquality(t *testing.T) {
	donor := `module fveqdonor;
export func twice(int n): int { return n * 2; }
export func shape(int n): int { return n; }
export func shape(string s): string { return s; }
export func twiceValue(): callable { return twice; }
export class Tool { static func make(): int { return 7; } }
`
	main := `import io;
import reflect;
import fveqdonor;
from fveqdonor import twice, Tool;
func plain(int n): int { return n; }
func over(int n): int { return n; }
func over(string s): string { return s; }
class K { static func make(): int { return 1; } func m(): int { return 2; } }
class Sub extends K {}
callable held = plain;
io.println([plain == plain, held == plain, held != plain, reflect.function("plain") == plain, reflect.function(plain) == plain, plain == over]);
io.println([over == over, reflect.function("over") == over]);
io.println([twice == fveqdonor.twice, reflect.function("fveqdonor.twice") == fveqdonor.twice, reflect.function("twice") == twice, fveqdonor.twiceValue() == twice, fveqdonor.shape == fveqdonor.shape]);
io.println([K.make == K.make, Sub.make == K.make, reflect.staticMethod(K, "make") == K.make, reflect.staticMethod(Tool, "make") == Tool.make]);
K k = K();
callable a = func(int x): int { return x; };
callable b = func(int x): int { return x; };
io.println([k.m == k.m, a == a, a == b, a != b]);
io.println([[plain].contains(plain), reflect.function("plain") in [plain], [plain, twice].indexOf(fveqdonor.twice)]);
set<any> s = {plain, reflect.function("plain"), twice, fveqdonor.twice, over, reflect.function("over")};
dict<any, string> d = {};
d[plain] = "p";
d[reflect.function("plain")] = "q";
d[twice] = "t";
io.println([s.length(), reflect.function("plain") in s, d.length(), d[plain], d[fveqdonor.twice]]);
`
	want := "[true, true, false, true, true, false]\n" +
		"[true, true]\n" +
		"[true, true, true, true, true]\n" +
		"[true, true, true, true]\n" +
		"[false, true, false, true]\n" +
		"[true, true, 1]\n" +
		"[3, true, 2, \"q\", \"t\"]\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"fveqdonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
