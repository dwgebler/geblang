package bytecode_test

import "testing"

const boundMethodDecoratorSource = `import io;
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
io.println(D().m(x: 4));
io.println(D().m(...[5]));
let sv = C.s;
io.println(sv(2));
`

func TestBoundMethodDecoratorWithoutLoaderOnBothBackends(t *testing.T) {
	want := "12\n12\n11\n13\n[12, 13]\n14\n11\n8\n15\n16\n21\n"
	ev, vm := parityOutputs(t, boundMethodDecoratorSource)
	if ev != vm || ev != want {
		t.Fatalf("no loader: evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
	ev, vm = parityModuleOutputs(t, map[string]string{}, boundMethodDecoratorSource)
	if ev != vm || ev != want {
		t.Fatalf("loader: evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
