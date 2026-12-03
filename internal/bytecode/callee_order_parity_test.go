package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const calleeOrderSource = `import io;
func side(): int { io.println("side"); return 1; }
func show(Error e): void { io.println("${typeof(e)} ${e.message}"); }
interface Shape { func area(): int; }
class Sq implements Shape { func area(): int { return 1; } }
class Holder {
    any v = 5;
    any nothing = null;
    func get(): any { return 5; }
    func run(): void {
        try { (this.v)(side()); } catch (Error e) { show(e); }
    }
}
class SubHolder extends Holder {}
let n = 5;
any text = "str";
let h = Holder();
let xs = [1, 2];
let d = {"k": 3};
any nn = null;
Shape s = Sq();
any sa = s;
try { n(side()); } catch (Error e) { show(e); }
try { text(side()); } catch (Error e) { show(e); }
try { (h.v)(side()); } catch (Error e) { show(e); }
h.run();
SubHolder().run();
try { xs[0](side()); } catch (Error e) { show(e); }
try { d["k"](side()); } catch (Error e) { show(e); }
try { h.get()(side()); } catch (Error e) { show(e); }
try { nn(side()); } catch (Error e) { show(e); }
try { (h.nothing)(side()); } catch (Error e) { show(e); }
try { sa(side()); } catch (Error e) { show(e); }
try { s(side()); } catch (Error e) { show(e); }
try { n(...[side()]); } catch (Error e) { show(e); }
try { n(x: side()); } catch (Error e) { show(e); }
try { (5)(side()); } catch (Error e) { show(e); }
try { n(1, n); } catch (Error e) { show(e); }
func local(): void {
    let m = 5;
    try { m(side()); } catch (Error e) { show(e); }
    try { m(n); } catch (Error e) { show(e); }
    let f = func(): void {
        try { m(side(), side()); } catch (Error e) { show(e); }
    };
    f();
}
local();
callable cf = func(int x): int { return x + 1; };
io.println(cf(side()));
io.println((func(int x): int { return x * 2; })(side()));
let K = Sq;
io.println(K().area());
`

func TestNonCallableCalleeRaisesBeforeArguments(t *testing.T) {
	ev, vm := parityOutputs(t, calleeOrderSource)
	want := strings.Join([]string{
		"RuntimeError n is not callable",
		"RuntimeError text is not callable",
		"RuntimeError h.v is not callable",
		"RuntimeError this.v is not callable",
		"RuntimeError this.v is not callable",
		"RuntimeError xs[0] is not callable",
		`RuntimeError d["k"] is not callable`,
		"RuntimeError h.get() is not callable",
		"RuntimeError nn is not callable",
		"RuntimeError h.nothing is not callable",
		"RuntimeError sa is not callable",
		"RuntimeError s is not callable",
		"RuntimeError n is not callable",
		"RuntimeError n is not callable",
		"RuntimeError 5 is not callable",
		"RuntimeError n is not callable",
		"RuntimeError m is not callable",
		"RuntimeError m is not callable",
		"RuntimeError m is not callable",
		"side",
		"2",
		"side",
		"2",
		"1",
	}, "\n") + "\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestNonCallableModuleMemberRaisesBeforeArguments(t *testing.T) {
	dir := t.TempDir()
	donor := `module callee_order_donor;
export let V = 5;
export const C = "s";
export any N = null;
export func add(int a, int b): int { return a + b; }
export class Base {
    any held = 3;
    func call(): string {
        try { (this.held)(callee_order_side()); } catch (Error e) { return "${typeof(e)} ${e.message}"; }
        return "called";
    }
}
export func callee_order_side(): int { return 1; }
`
	if err := os.WriteFile(filepath.Join(dir, "callee_order_donor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import callee_order_donor;
import callee_order_donor as al;
from callee_order_donor import V, C, add;
func side(): int { io.println("side"); return 1; }
func show(Error e): void { io.println("${typeof(e)} ${e.message}"); }
class Derived extends al.Base {}
try { callee_order_donor.V(side()); } catch (Error e) { show(e); }
try { al.C(side()); } catch (Error e) { show(e); }
try { al.N(side()); } catch (Error e) { show(e); }
try { al.V(x: side()); } catch (Error e) { show(e); }
try { al.V(...[side()]); } catch (Error e) { show(e); }
try { V(side()); } catch (Error e) { show(e); }
try { C(side()); } catch (Error e) { show(e); }
io.println(Derived().call());
io.println(al.add(side(), 2));
io.println(add(side(), 3));
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := strings.Join([]string{
		"RuntimeError callee_order_donor.V is not callable",
		"RuntimeError al.C is not callable",
		"RuntimeError al.N is not callable",
		"RuntimeError al.V is not callable",
		"RuntimeError al.V is not callable",
		"RuntimeError V is not callable",
		"RuntimeError C is not callable",
		"RuntimeError this.held is not callable",
		"side",
		"3",
		"side",
		"4",
	}, "\n") + "\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
