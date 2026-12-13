package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const signatureTypeSource = `import io;

class A {}
class B extends A {}
class Doubler {
    func __invoke(int x): int { return x * 2; }
}
class ChildDoubler extends Doubler {}
class Plain {}
class Counter {
    int base = 10;
    func add(int n): int { return this.base + n; }
    func label(string s): string { return s; }
}
class Holder {
    func(int): int op;
    func Holder(func(int): int op) { this.op = op; }
    func run(int n): int { return (this.op)(n); }
}

func apply(int a, func(int x): int f): int { return f(a); }

func tryApply(string label, any f): void {
    try {
        io.println("${label}: ${apply(3, f)}");
    } catch (TypeError e) {
        io.println("${label}: rejected");
    }
}

func attempt(string label, func(): void body): void {
    try {
        body();
        io.println("${label}: accepted");
    } catch (TypeError e) {
        io.println("${label}: rejected");
    }
}

func takesDecimal(decimal d): int { return typeof(d) == "decimal" ? 1 : 0; }
func takesEither(float | decimal d): int { return 5; }
func takesString(string s): int { return 2; }
func twoArgs(int a, int b): int { return a + b; }
func withDefault(int a, int b = 10): int { return a + b; }
func returnsString(int a): string { return "x"; }
func variadic(int... xs): int { return xs.length(); }
func untypedReturn(int a) { return a; }
func one(int a): int { return a; }

func useA(func(B): A f): string { return "ok"; }
func aToB(A a): B { return B(); }
func bToB(B b): B { return B(); }

func pick(bool b): func(int): int {
    if (b) { return (int n) => n * 2; }
    return (int n) => n * 3;
}
func badReturn(): func(int): int {
    any f = (string s) => 1;
    return f;
}
func mapAll<T, U>(list<T> xs, func(T): U f): list<U> {
    list<U> out = [];
    for (x in xs) { out.push(f(x)); }
    return out;
}
func twice(func(func(int): int): int g): int { return g((int n) => n + 1); }
func ignoresResult(func(int): void f): string { f(1); return "void ok"; }

tryApply("lambda", (int n) => n + 1);
tryApply("any param", func(any n): int { return 7; });
tryApply("decimal param", takesDecimal);
tryApply("ambiguous param", takesEither);
tryApply("string param", takesString);
tryApply("two args", twoArgs);
tryApply("default", withDefault);
tryApply("returns string", returnsString);
tryApply("variadic", variadic);
tryApply("untyped return", untypedReturn);
tryApply("invoke", Doubler());
tryApply("inherited invoke", ChildDoubler());
tryApply("plain", Plain());

io.println(useA(aToB));
io.println(useA(bToB));
any bToString = func(B b): string { return "s"; };
attempt("string return", () => { useA(bToString); });
io.println(ignoresResult(returnsString));

?func(): void maybe = null;
io.println(maybe == null);
any badTwo = twoArgs;
any badString = takesString;
func(int): int stored = one;
attempt("assign", () => { stored = badString; });
attempt("list literal", () => { list<func(int): int> bad = [badTwo]; });
list<func(int): int> fns = [one];
attempt("push", () => { fns.push(badTwo); });
dict<string, func(int): int> table = {"a": one};
attempt("dict write", () => { table["b"] = badTwo; });

let c = Counter();
io.println(one instanceof func(int): int);
io.println(twoArgs instanceof func(int): int);
io.println(c.add instanceof func(int): int);
io.println(c.label instanceof func(int): int);
io.println(Doubler() instanceof func(int): int);
func(int): int bound = c.add;
io.println(bound(5));
any badLabel = c.label;
attempt("bound label", () => { func(int): int b2 = badLabel; });

let h = Holder(one);
io.println(h.run(4));
attempt("field", () => { h.op = badTwo; });
attempt("constructor", () => { Holder(badTwo); });

io.println(pick(true)(5));
attempt("return", () => { badReturn(); });
io.println(mapAll([1, 2, 3], (int x) => "v${x}"));
io.println(twice((func(int): int f) => f(10)));

let casted = one as func(int): int;
io.println(casted(9));
attempt("cast", () => { let bad = badTwo as func(int): int; });
`

const signatureTypeExpected = `lambda: 4
any param: 7
decimal param: 1
ambiguous param: rejected
string param: rejected
two args: rejected
default: 13
returns string: rejected
variadic: 1
untyped return: 3
invoke: 6
inherited invoke: 6
plain: rejected
ok
ok
string return: rejected
void ok
true
assign: rejected
list literal: rejected
push: rejected
dict write: rejected
true
false
true
false
true
15
bound label: rejected
4
field: rejected
constructor: rejected
10
return: rejected
["v1", "v2", "v3"]
11
9
cast: rejected
`

func TestSignatureTypesParity(t *testing.T) {
	eval, vm := parityOutputs(t, signatureTypeSource)

	if eval != vm {
		t.Fatalf("evaluator/VM mismatch\nevaluator:\n%s\nvm:\n%s", eval, vm)
	}
	if eval != signatureTypeExpected {
		t.Fatalf("unexpected output:\n%s", eval)
	}
}

const signatureTypeLibModule = `module siglib;

export class Doubler {
    func __invoke(int n): int { return n * 2; }
}

export class Shouter {
    func __invoke(string s): string { return s; }
}

export func inc(int n): int { return n + 1; }

export func apply(int a, func(int): int f): int { return f(a); }
`

const signatureTypeCrossModuleSource = `import io;
import math;
import siglib;

class Tripler extends siglib.Doubler {}

func local(int a, func(int): int f): int { return f(a); }
func attempt(string label, func(): void body): void {
    try {
        body();
        io.println("${label}: accepted");
    } catch (TypeError e) {
        io.println("${label}: rejected");
    }
}

io.println(local(2, siglib.Doubler()));
io.println(local(2, Tripler()));
io.println(local(2, siglib.inc));
io.println(siglib.apply(2, Tripler()));
io.println(siglib.apply(2, (int n) => n - 1));
io.println(siglib.apply(-4, math.abs));
any shouter = siglib.Shouter();
attempt("local shouter", () => { local(2, shouter); });
attempt("imported shouter", () => { siglib.apply(2, shouter); });
any pair = (int a, int b) => a;
attempt("imported arity", () => { siglib.apply(2, pair); });
io.println(siglib.Doubler() instanceof func(int): int);
io.println(siglib.Shouter() instanceof func(int): int);
`

const signatureTypeCrossModuleExpected = `4
4
3
4
1
4
local shouter: rejected
imported shouter: rejected
imported arity: rejected
true
false
`

func TestSignatureTypesCrossModuleParity(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "siglib.gb"), []byte(signatureTypeLibModule), 0o644); err != nil {
		t.Fatal(err)
	}

	eval, vm := parityOutputsModulesDir(t, dir, signatureTypeCrossModuleSource)

	if eval != vm {
		t.Fatalf("evaluator/VM mismatch\nevaluator:\n%s\nvm:\n%s", eval, vm)
	}
	if eval != signatureTypeCrossModuleExpected {
		t.Fatalf("unexpected output:\n%s", eval)
	}
}
