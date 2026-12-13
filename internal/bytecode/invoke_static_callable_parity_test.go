package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const invokeStaticCallableSource = `import io;

interface Fn {
    func __invoke(int n): int;
}

class Own implements Fn {
    func __invoke(int n): int { return n * 3; }
}

class Child extends Own {}

class Box {
    func f;
    func Box(func f) { this.f = f; }
    func take(callable g): int { return g(1); }
    static func stat(function g): int { return g(2); }
}

func local(int a, func f): int { return f(a); }
func named(func f, int a = 1): int { return f(a); }
func viaFn(Fn x): int { return local(1, x); }
func pick(func g): string { return "func"; }
func pick(Own o): string { return "Own"; }

let o = Own();
io.println(local(2, Own()));
io.println(local(2, Child()));
io.println(local(2, o));
io.println(named(f: Child()));
io.println(Box(Own()).take(Child()));
io.println(Box.stat(Child()));
io.println(viaFn(Child()));
let b = Box(Own());
b.f = Child();
io.println((b.f)(4));
try {
    pick(Own());
} catch (RuntimeError e) {
    io.println(e.message);
}
`

func TestInvokeInstancesPassStaticCallableChecksParity(t *testing.T) {
	eval, vm := parityOutputs(t, invokeStaticCallableSource)

	if eval != vm {
		t.Fatalf("evaluator/VM mismatch\nevaluator:\n%s\nvm:\n%s", eval, vm)
	}
	if want := "6\n6\n6\n3\n3\n6\n3\n12\nambiguous overload for pick\n"; eval != want {
		t.Fatalf("unexpected output:\n%s", eval)
	}
}

const invokeStaticCallableLib = `module invokelib;

export class Doubler {
    func __invoke(int n): int { return n * 2; }
}

export func apply(int a, func f): int { return f(a); }
`

const invokeStaticCallableCrossSource = `import io;
import invokelib;

class Tripler extends invokelib.Doubler {}

class Own {
    func __invoke(int n): int { return n * 3; }
}

class OwnChild extends Own {}

func local(int a, func f): int { return f(a); }

io.println(invokelib.apply(2, Tripler()));
io.println(invokelib.apply(2, OwnChild()));
io.println(invokelib.apply(2, invokelib.Doubler()));
io.println(local(2, Tripler()));
`

func TestInvokeInstancesPassStaticCallableChecksCrossModuleParity(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "invokelib.gb"), []byte(invokeStaticCallableLib), 0o644); err != nil {
		t.Fatal(err)
	}

	eval, vm := parityOutputsModulesDir(t, dir, invokeStaticCallableCrossSource)

	if eval != vm {
		t.Fatalf("evaluator/VM mismatch\nevaluator:\n%s\nvm:\n%s", eval, vm)
	}
	if want := "4\n6\n4\n4\n"; eval != want {
		t.Fatalf("unexpected output:\n%s", eval)
	}
}
