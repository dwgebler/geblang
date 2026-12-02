package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const functionValueCallsSource = `import io;

func inc(int x): int { return x + 1; }
func half(float x): float { return x / 2; }
func quarter(decimal x): decimal { return x / 4; }
func withDefault(int x, int y = 10): int { return x + y; }
func total(int ...xs): int { int t = 0; for (int x in xs) { t = t + x; } return t; }
func ident<T>(T x): T { return x; }
func upTo(int n) { for (int i = 0; i < n; i++) { yield i; } }
async func tripled(int x): int { return x * 3; }
func boom(int x): int { throw ValueError("boom ${x}"); }
func adder(int base): callable { return func(int x): int { return x + base; }; }
func pair(int a, int b): callable { return func(int x): int { return x + a * 10 + b; }; }
func counter(): callable {
    int count = 0;
    return func(): int { count = count + 1; return count; };
}
func fact(int n): int {
    callable self = fact;
    if (n <= 1) { return 1; }
    return n * self(n - 1);
}
class Holder {
    int v;
    func Holder(int v) { this.v = v; }
    func reader(): callable { return func(int x): int { return this.v + x; }; }
    func named(): callable { func read(int x): int { return this.v * x; } return read; }
}
func show(string tag, callable f): void {
    try { io.println(tag + ": ${f()}"); } catch (Error e) { io.println(tag + ": " + e.class + " " + e.message); }
}

callable f = inc;
callable h = half;
callable q = quarter;
callable w = withDefault;
callable t = total;
callable i = ident;
callable g = upTo;
callable l = tripled;
callable b = boom;
callable a = adder(5);
callable p = pair(3, 4);
callable c = counter();
Holder hold = Holder(7);
callable r = hold.reader();
callable n = hold.named();
show("inc", () => f(1));
show("half", () => h(3));
show("half type", () => typeof(h(3)));
show("quarter", () => q(3));
show("default", () => w(1));
show("default given", () => w(1, 2));
show("variadic", () => t(1, 2, 3));
show("generic", () => i("x"));
for (int v in g(3)) { io.println("gen ${v}"); }
io.println("async ${await l(2)}");
show("adder", () => a(1));
show("pair", () => p(1));
c();
c();
show("counter", () => c());
show("fact", () => fact(6));
show("reader", () => r(1));
show("named", () => n(3));
int sum = 0;
for (int k = 0; k < 5; k++) { sum = sum + f(k) + a(k); }
io.println("loop ${sum}");
any word = "x";
show("bad type", () => f(word));
show("missing", () => f());
show("extra", () => f(1, 2));
show("closure bad type", () => a(word));
show("closure missing", () => p());
show("throws", () => b(4));
`

func TestFunctionValueCalls_MatchDirectCallsOnBothBackends(t *testing.T) {
	ev, vm := parityOutputs(t, functionValueCallsSource)
	want := `inc: 2
half: 1.5
half type: float
quarter: 0.75
default: 11
default given: 3
variadic: 6
generic: x
gen 0
gen 1
gen 2
async 6
adder: 6
pair: 35
counter: 3
fact: 720
reader: 8
named: 21
loop 50
bad type: TypeError inc expects int for parameter 'x', got string
missing: RuntimeError inc missing argument x
extra: RuntimeError inc expects at most 1 arguments, got 2
closure bad type: TypeError <closure> expects int for parameter 'x', got string
closure missing: RuntimeError <closure> missing argument x
throws: ValueError boom 4
`
	if ev != want {
		t.Fatalf("evaluator output mismatch:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output mismatch:\n%s\nwant:\n%s", vm, want)
	}
}

func TestFunctionValueCalls_ImportedValuesOnBothBackends(t *testing.T) {
	dir := t.TempDir()
	donor := `module fvdonor;
export func twice(int x): int { return x * 2; }
export func scaler(int factor): callable { return func(int x): int { return x * factor; }; }
func half(float x): float { return x / 2; }
export func halver(): callable { callable h = half; return h; }
export func callLocal(int n): int {
    callable s = scaler(2);
    int t = 0;
    for (int i = 0; i < n; i++) { t = t + s(i); }
    return t;
}
`
	if err := os.WriteFile(filepath.Join(dir, "fvdonor.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import fvdonor;
callable f = fvdonor.twice;
callable s = fvdonor.scaler(3);
int sum = 0;
for (int i = 0; i < 4; i++) { sum = sum + f(i) + s(i); }
io.println(sum);
io.println(fvdonor.halver()(3));
io.println(fvdonor.callLocal(4));
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "30\n1.5\n12\n"
	if ev != want {
		t.Fatalf("evaluator output mismatch:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output mismatch:\n%s\nwant:\n%s", vm, want)
	}
}
