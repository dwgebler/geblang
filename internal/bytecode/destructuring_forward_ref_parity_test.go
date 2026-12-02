package bytecode_test

import "testing"

func TestDestructuredTopLevelForwardReferenceParity(t *testing.T) {
	source := `import io;
func early(): string {
    try { return "${a}"; } catch (Error e) { return e.message; }
}
func plainEarly(): string {
    try { return "${plain}"; } catch (Error e) { return e.message; }
}
func f(): string { return "${a} ${b} ${x} ${y} ${p} ${q}"; }
class K {
    func show(): string { return "${a}-${x}-${p}"; }
    static func s(): int { return b + q; }
}
class Sub extends K {}
let g = func(): int { return a + y; };
io.println(early());
io.println(plainEarly());
const [a, b] = [1, 2];
let {x, y} = {"x": 10, "y": 20};
let p, q = [5, 6];
let plain = 0;
func mutate(): void { x = x + 1; p = p * 2; }
io.println(f());
io.println([K().show(), Sub().show(), K.s(), g()]);
mutate();
io.println(f());
`
	ev, vm := parityOutputs(t, source)
	want := "\"a\" is not declared\n\"plain\" is not declared\n1 2 10 20 5 6\n[\"1-10-5\", \"1-10-5\", 8, 21]\n1 2 11 20 10 6\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestDestructuredForwardReferenceInModuleParity(t *testing.T) {
	modules := map[string]string{"fwd.gb": `module fwd;
export func total(): int { return a + b + c + d; }
export class Box { func get(): int { return c * 10; } }
let [a, b] = [1, 2];
const {c} = {"c": 3};
let d, e = [4, 5];
`}
	main := `import io;
import fwd;
io.println([fwd.total(), fwd.Box().get()]);
`
	ev, vm := parityModuleOutputs(t, modules, main)
	want := "[10, 30]\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
