package semantic_test

import (
	"slices"
	"testing"
)

const signatureTypeChecks = `class A {}
class B extends A {}
class Doubler {
    func __invoke(int x): int { return x * 2; }
}
class Plain {}
type IntOp = func(int): int;
func apply(int a, func(int x): int f): int { return f(a); }
func applyOp(int a, IntOp f): int { return f(a); }
func useA(func(B): A f): string { return "ok"; }
func nested(func(func(int): int): int g): int { return g((int n) => n); }
func mapAll<T, U>(list<T> xs, func(T): U f): list<U> { return []; }
func ignore(func(int): void f) {}
func one(int a): int { return a; }
func withDefault(int a, int b = 1): int { return a; }
func variadic(int... xs): int { return 0; }
func aToB(A a): B { return B(); }
func takesString(string s): int { return 1; }
func twoArgs(int a, int b): int { return a; }
func returnsString(int a): string { return "x"; }
apply(1, one);
apply(1, withDefault);
apply(1, variadic);
apply(1, (int n) => n);
apply(1, Doubler());
applyOp(1, one);
useA(aToB);
nested((func(int): int f) => f(1));
mapAll([1], (int x) => "s");
ignore(returnsString);
apply(1, takesString);
apply(1, twoArgs);
apply(1, returnsString);
apply(1, Plain());
nested((func(string): int f) => 1);
func(int): int stored = one;
stored = takesString;
`

func TestSignatureTypesCheckedStatically(t *testing.T) {
	diagnostics := analyzeInput(t, signatureTypeChecks)

	var lines []int
	for _, d := range diagnostics {
		lines = append(lines, d.Line)
	}
	slices.Sort(lines)
	if want := []int{31, 32, 33, 35, 37}; !slices.Equal(lines, want) {
		t.Fatalf("diagnostic lines: got %v, want %v\n%#v", lines, want, diagnostics)
	}
}

const signatureTypeConformance = `interface Maker {
    func make(): func(int): int;
    func take(func(int): int f): int;
}
class Good implements Maker {
    func make(): func(int): int { return (int n) => n; }
    func take(func(int): int f): int { return 1; }
}
class BadParam implements Maker {
    func make(): func(int): int { return (int n) => n; }
    func take(func(string): int f): int { return 1; }
}
class BadReturn implements Maker {
    func make(): func(string): int { return (string s) => 1; }
    func take(func(int): int f): int { return 1; }
}
class Box<T> {
    T v;
    func Box(T v) { this.v = v; }
}
Box<func(int): int> b = Box<func(int): int>((int n) => n);
Box<func(string): int> c = b;
func(Missing): int unknown = null;
`

func TestSignatureTypesInConformanceAndInvariance(t *testing.T) {
	diagnostics := analyzeInput(t, signatureTypeConformance)

	var lines []int
	for _, d := range diagnostics {
		lines = append(lines, d.Line)
	}
	slices.Sort(lines)
	if want := []int{9, 13, 22, 23, 23}; !slices.Equal(lines, want) {
		t.Fatalf("diagnostic lines: got %v, want %v\n%#v", lines, want, diagnostics)
	}
}

const signatureTypeGenerics = `class A {}
class B extends A {}
func keep<T>(T v, func(T): bool p): bool { return p(v); }
func keepFirst<T>(func(T): bool p, T v): bool { return p(v); }
func twice<T>(T v, func(T): T f): T { return f(f(v)); }
keep(3, (int n) => n > 1);
keep(B(), (A a) => true);
int r = twice(2, (int n) => n + 1);
keep(3, (string s) => true);
keepFirst((string s) => true, 3);
keep(A(), (B b) => true);
`

func TestSignatureTypesBindTypeParametersFromOtherArguments(t *testing.T) {
	diagnostics := analyzeInput(t, signatureTypeGenerics)

	var lines []int
	for _, d := range diagnostics {
		lines = append(lines, d.Line)
	}
	slices.Sort(lines)
	if want := []int{9, 10, 11}; !slices.Equal(lines, want) {
		t.Fatalf("diagnostic lines: got %v, want %v\n%#v", lines, want, diagnostics)
	}
}
