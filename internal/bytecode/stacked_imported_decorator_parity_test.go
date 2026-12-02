package bytecode_test

import "testing"

func TestStackedImportedDecoratorsForwardReceiverOnBothBackends(t *testing.T) {
	modules := map[string]string{
		"sidpa.gb": `module sidpa;
export func plus(any next): any { return func(int x): any { return next(x) + 1; }; }
export func times(any next): any { return func(int x): any { return next(x) * 2; }; }
export class Pair {
    int base = 100;
    @plus @times func s(int x): int { return x + this.base; }
    @plus @times async func a(int x): int { return x + this.base; }
}
`,
		"sidpb.gb": `module sidpb;
export func minus(any next): any { return func(int x): any { return next(x) - 3; }; }
`,
	}
	source := `import io;
import reflect;
import sidpa;
from sidpa import plus, times;
from sidpb import minus;
func local10(any next): any { return func(int x): any { return next(x) + 10; }; }
class C {
    int base = 5;
    @plus @times func s(int x): int { return x + this.base; }
    @plus @times async func a(int x): int { return x + this.base; }
    @plus @times static func st(int x): int { return x; }
    @plus @times static async func sta(int x): int { return x; }
    @plus @times @minus async func three(int x): int { return x + this.base; }
    @minus @plus @times @plus func four(int x): int { return x + this.base; }
    @local10 @plus @times async func mixed(int x): int { return x + this.base; }
    @plus @local10 @times async func mixed2(int x): int { return x + this.base; }
    @minus @times async func twoMods(int x): int { return x + this.base; }
}
class D extends C { func D() { this.base = 50; } }
enum E { A, B;
    @plus @times func s(int x): int { return x; }
    @plus @times async func a(int x): int { return x; }
}
class P extends sidpa.Pair {}
async func viaTask(C c): int { return await c.three(2); }
io.println([C().s(1), await C().a(1), C.st(1), await C.sta(1)]);
io.println([await C().three(1), C().four(1), await C().mixed(1), await C().mixed2(1), await C().twoMods(1)]);
io.println([D().s(1), await D().a(1), await D().three(1), await D().mixed(1), await D().twoMods(1)]);
io.println([E.A.s(1), await E.B.a(1)]);
io.println([sidpa.Pair().s(1), await sidpa.Pair().a(1), P().s(1), await P().a(1)]);
let mv = D().a;
let mv2 = D().three;
io.println([await mv(1), await mv2(1)]);
io.println(await reflect.method(D(), "a")(1));
io.println(await reflect.method(D(), "twoMods")(1));
io.println(await reflect.staticMethod(C, "sta")(1));
io.println(await reflect.method(P(), "a")(1));
io.println(await viaTask(D()));
`
	want := "[13, 13, 3, 3]\n[7, 12, 23, 23, 9]\n[103, 103, 97, 113, 99]\n[3, 3]\n[203, 203, 203, 203]\n[103, 97]\n103\n99\n3\n203\n99\n"
	ev, vm := parityModuleOutputs(t, modules, source)
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
