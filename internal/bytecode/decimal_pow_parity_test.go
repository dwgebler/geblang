package bytecode_test

import "testing"

func TestDecimalPowAndNumericOperatorErrorsParity(t *testing.T) {
	source := `import io;
func show(string label, func run) {
    try { io.println("${label}: ${run()}"); } catch (any e) { io.println("${label}: ${typeof(e)} ${e.message}"); }
}
func v(any x): any { return x; }
class Acc {
    decimal total = 1.5;
    func square(): decimal { return this.total ** 2; }
}
let big = 99999999999999999999999;
show("dec**int", () => 1.5 ** 2);
show("int**dec", () => 2 ** 1.5);
show("dec**dec", () => 1.5 ** 2.0);
show("int**decint", () => 2 ** 3.0);
show("neg exp", () => 2.0 ** -2);
show("exact", () => 1.1 ** 30);
show("frac", () => 1.5 ** 2.5);
show("zero zero", () => v(0.0) ** v(0));
show("zero neg", () => v(0.0) ** v(-1));
show("int zero neg", () => v(0) ** v(-1.0));
show("zero neg frac", () => v(0.0) ** v(-0.5));
show("nan", () => v(-2.0) ** v(0.5));
show("big exp", () => v(1.5) ** v(big));
show("big base", () => v(big) ** v(2.0));
show("mix", () => v(1.5) ** v(2f));
show("method", () => Acc().square());
show("compound", () => { Acc a = Acc(); a.total **= 3; return a.total; });
show("int neg", () => v(2) ** v(-1));
show("bigint neg", () => v(big) ** v(-1));
show("dec intdiv zero", () => v(7.5) // v(0));
show("int intdiv dec zero", () => v(7) // v(0.0));
show("dec and", () => v(1.5) & v(1));
show("int or float", () => v(2) | v(1.5f));
show("float shift", () => v(1.5f) >> v(2));
show("dec and float", () => v(1.5) & v(1.5f));
`
	want := `dec**int: 2.25
int**dec: 2.8284271247
dec**dec: 2.25
int**decint: 8.0
neg exp: 0.25
exact: 17.4494022689
frac: 2.7556759606
zero zero: 1.0
zero neg: RuntimeError zero cannot be raised to a negative exponent
int zero neg: RuntimeError zero cannot be raised to a negative exponent
zero neg frac: RuntimeError decimal exponent result is not finite
nan: RuntimeError decimal exponent result is not finite
big exp: RuntimeError decimal exponent is out of int64 range
big base: 9999999999999999999999800000000000000000000001.0
mix: TypeError cannot mix decimal and float in ** (got decimal and float): cast one side - 'as float' drops decimal exactness, 'as decimal' adopts the float's imprecision
method: 2.25
compound: 3.375
int neg: RuntimeError exponent must be a non-negative int64
bigint neg: RuntimeError exponent must be a non-negative int64
dec intdiv zero: RuntimeError decimal integer division by zero
int intdiv dec zero: RuntimeError decimal integer division by zero
dec and: TypeError unsupported operands for &: decimal and int
int or float: TypeError unsupported operands for |: int and float
float shift: TypeError unsupported operands for >>: float and int
dec and float: TypeError unsupported operands for &: decimal and float
`
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
