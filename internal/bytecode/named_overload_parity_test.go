package bytecode_test

import (
	"strings"
	"testing"
)

const namedOverloadSource = `
EXPORT class P {
    func k(float b, int a): string { return "b,a"; }
    func k(int d, int b): string { return "d,b"; }
    static func s(float b, int a): string { return "b,a"; }
    static func s(int d, int b): string { return "d,b"; }
    func __invoke(float b, int a): string { return "b,a"; }
    func __invoke(int d, int b): string { return "d,b"; }
    func t(any c, int d): string { return "c,d"; }
    func t(int a, any b): string { return "a,b"; }
    func dflt(any a): string { return "a"; }
    func dflt(any b, int c = 2): string { return "b"; }
    func rest(float b, int a = 2): string { return "b,a"; }
    func rest(int a, int ...r): string { return "a,r"; }
    func own<T>(T b, int a): string { return "b,a ${T}"; }
    func own<T>(int d, T b): string { return "d,b ${T}"; }
    async func task(float b, int a): string { return "b,a"; }
    async func task(int d, int b): string { return "d,b"; }
    func gen(float b, int a): Generator<string> { yield "b,a"; }
    func gen(int d, int b): Generator<string> { yield "d,b"; }
    @keep func deco(float b, int a): string { return "b,a"; }
    @keep func deco(int d, int b): string { return "d,b"; }
}
EXPORT interface I {
    func k(float b, int a): string { return "b,a"; }
    func k(int d, int b): string { return "d,b"; }
}
EXPORT enum E {
    X;
    func k(float b, int a): string { return "b,a"; }
    func k(int d, int b): string { return "d,b"; }
}
EXPORT class First { func k(float b, int a): string { return "b,a"; } static func s(float b, int a): string { return "b,a"; } }
EXPORT func f(float b, int a): string { return "b,a"; }
EXPORT func f(int d, int b): string { return "d,b"; }
`

const namedOverloadMain = `
class Sub extends LIB.P {
    func up(int n): string { return parent.k(b: n, a: n); }
    func upSpread(int n): string { return parent.k(...{"b": n, "a": n}); }
    func upOwn(int n): string { return parent.own<float>(b: n, a: n); }
}
class Deep extends Sub { }
class Both extends LIB.First { func k(int d, int b): string { return "d,b"; } static func s(int d, int b): string { return "d,b"; } }
class Impl implements LIB.I { }
func last(any items): any { any seen = null; for (item in items) { seen = item; } return seen; }
int n = 1;
any v = 1;
any anyP = LIB.P();
?LIB.P maybe = LIB.P();
any cls = LIB.P;
let invoked = LIB.P();
let method = LIB.P().k;
let subMethod = Sub().k;
let bothMethod = Both().k;
let static_ = LIB.P.s;
let function = LIB.f;
LIB.I impl = Impl();
`

func TestNamedCall_KeepsTheOverloadTheNamesChose(t *testing.T) {
	calls := map[string]struct{ call, want string }{
		"method":                   {`LIB.P().k(b: n, a: n)`, "b,a"},
		"method literals":          {`LIB.P().k(b: 1, a: 1)`, "b,a"},
		"method any values":        {`LIB.P().k(b: v, a: v)`, "b,a"},
		"method other names":       {`LIB.P().k(b: n, d: n)`, "d,b"},
		"method positional":        {`LIB.P().k(n, n)`, "d,b"},
		"method position and name": {`LIB.P().k(n, a: n)`, "b,a"},
		"method dict spread":       {`LIB.P().k(...{"b": n, "a": n, "z": n})`, "b,a"},
		"method name and spread":   {`LIB.P().k(b: n, ...{"a": n})`, "b,a"},
		"method tie":               {`LIB.P().t(c: n, d: n)`, "c,d"},
		"method default":           {`LIB.P().dflt(b: n)`, "b"},
		"method rest":              {`LIB.P().rest(b: n)`, "b,a"},
		"method type argument":     {`LIB.P().own<float>(b: n, a: n)`, "b,a float"},
		"any receiver":             {`anyP.k(b: n, a: n)`, "b,a"},
		"optional receiver":        {`maybe?.k(b: n, a: n)`, "b,a"},
		"method value":             {`method(b: n, a: n)`, "b,a"},
		"inherited method":         {`Deep().k(b: n, a: n)`, "b,a"},
		"inherited method value":   {`subMethod(b: n, a: n)`, "b,a"},
		"split overloads":          {`Both().k(b: n, a: n)`, "b,a"},
		"split overloads value":    {`bothMethod(b: n, a: n)`, "b,a"},
		"split overloads static":   {`Both.s(b: n, a: n)`, "b,a"},
		"static":                   {`LIB.P.s(b: n, a: n)`, "b,a"},
		"static literals":          {`LIB.P.s(b: 1, a: 1)`, "b,a"},
		"static dict spread":       {`LIB.P.s(...{"b": n, "a": n, "z": n})`, "b,a"},
		"static class value":       {`cls.s(b: n, a: n)`, "b,a"},
		"static value":             {`static_(b: n, a: n)`, "b,a"},
		"inherited static":         {`Deep.s(b: n, a: n)`, "b,a"},
		"parent method":            {`Deep().up(n)`, "b,a"},
		"parent dict spread":       {`Deep().upSpread(n)`, "b,a"},
		"parent type argument":     {`Deep().upOwn(n)`, "b,a float"},
		"callable object":          {`invoked(b: n, a: n)`, "b,a"},
		"callable any object":      {`anyP(b: n, a: n)`, "b,a"},
		"interface receiver":       {`impl.k(b: n, a: n)`, "b,a"},
		"interface default":        {`Impl().k(b: n, a: n)`, "b,a"},
		"enum case":                {`LIB.E.X.k(b: n, a: n)`, "b,a"},
		"function":                 {`LIB.f(b: n, a: n)`, "b,a"},
		"function value":           {`function(b: n, a: n)`, "b,a"},
		"decorated method":         {`LIB.P().deco(b: n, a: n)`, "b,a"},
		"async method":             {`async.await(LIB.P().task(b: n, a: n))`, "b,a"},
		"generator method":         {`last(LIB.P().gen(b: n, a: n))`, "b,a"},
		"callback":                 {`[1].map(func(int x): string { return LIB.P().k(b: x, a: x); })[0]`, "b,a"},
	}
	const keep = "func keep(callable c): callable { return c; }\n"
	for name, tc := range calls {
		t.Run(name, func(t *testing.T) {
			local := "import io;\nimport async;\n" + keep + strings.ReplaceAll(namedOverloadSource, "EXPORT ", "") +
				strings.ReplaceAll(namedOverloadMain+"io.println("+tc.call+");\n", "LIB.", "")
			ev, vm := parityOutputs(t, local)
			if ev != tc.want+"\n" || vm != tc.want+"\n" {
				t.Fatalf("one file, %s: evaluator %q, vm %q, want %q", tc.call, ev, vm, tc.want)
			}

			imported := map[string]string{"lib.gb": "module lib;\n" + keep + strings.ReplaceAll(namedOverloadSource, "EXPORT ", "export ")}
			main := "import io;\nimport async;\nimport lib;\n" + strings.ReplaceAll(namedOverloadMain+"io.println("+tc.call+");\n", "LIB.", "lib.")
			ev, vm = parityModuleOutputs(t, imported, main)
			if ev != tc.want+"\n" || vm != tc.want+"\n" {
				t.Fatalf("imported, %s: evaluator %q, vm %q, want %q", tc.call, ev, vm, tc.want)
			}
		})
	}
}

func TestDeferredNamedCall_KeepsTheOverloadTheNamesChose(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
class P {
    func k(float b, int a): void { io.println("k b,a"); }
    func k(int d, int b): void { io.println("k d,b"); }
    static func s(float b, int a): void { io.println("s b,a"); }
    static func s(int d, int b): void { io.println("s d,b"); }
}
func run(P p, int n): void {
    let value = p.k;
    defer p.k(b: n, a: n);
    defer P.s(b: n, a: n);
    defer value(b: n, a: n);
}
run(P(), 1);
`)

	want := "k b,a\ns b,a\nk b,a\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
