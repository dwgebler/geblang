package bytecode_test

import "testing"

func TestBoundMethodDecoratorKeepsReceiverOnBothBackends(t *testing.T) {
	source := `import io;
import reflect;
class W { any n; func W(any n) { this.n = n; } func call(int x): int { return (this.n)(x) + 1; } }
func deco(any next): any { return W(next).call; }
class C {
    int base = 10;
    @deco func m(int x): int { return x + this.base; }
    @deco static func s(int x): int { return x * 10; }
    func viaThis(): int { return this.m(0); }
}
class D extends C {}
io.println(C().m(1));
io.println(D().m(1));
io.println(C.s(1));
let mv = D().m;
io.println(mv(2));
io.println([1, 2].map(C().m));
io.println(reflect.method(D(), "m")(3));
io.println(C().viaThis());
class K { int k = 7; func get(int x): int { return this.k + x; } }
class H { any f; func H(any f) { this.f = f; } func run(): int { return (this.f)(1); } }
io.println(H(K().get).run());
`
	ev, vm := parityModuleOutputs(t, map[string]string{}, source)
	want := "12\n12\n11\n13\n[12, 13]\n14\n11\n8\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}

func TestBoundMethodDecoratorKeepsReceiverCrossModuleOnBothBackends(t *testing.T) {
	modules := map[string]string{"bmddonor.gb": `module bmddonor;
export class Wrap { any n; func Wrap(any n) { this.n = n; } func call(int x): int { return (this.n)(x) + 1; } }
export func plusOne(any next): any { return Wrap(next).call; }
export class Decorated { int base = 100; @plusOne func m(int x): int { return x + this.base; } }
`}
	source := `import io;
import bmddonor;
from bmddonor import plusOne;
class Local { int base = 1; @plusOne func m(int x): int { return x + this.base; } }
class Kid extends bmddonor.Decorated {}
io.println(Local().m(5));
io.println(bmddonor.Decorated().m(5));
io.println(Kid().m(5));
let mv = Kid().m;
io.println(mv(5));
`
	ev, vm := parityModuleOutputs(t, modules, source)
	want := "7\n106\n106\n106\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
