package bytecode_test

import "testing"

func TestParityReflectStaticOverloadValue(t *testing.T) {
	source := `import io;
import reflect;
class A {
    static func s(int x): string { return "i"; }
    static func s(string x): string { return "s"; }
}
class B extends A {}
class C extends A {
    static func s(bool b): string { return "b"; }
}
func probe(callable f): void {
    try { io.println(f()); } catch (Error e) { io.println("${e.class}: ${e.message}"); }
}
let v = reflect.staticMethod(A, "s");
let c = reflect.staticMethod(C, "s");
io.println("${v} ${c} ${typeof(v)}");
io.println([v(1), v("a"), c(true), c(2)]);
any a = [1];
probe(func(): any { return v(a); });
probe(func(): any { let w = reflect.staticMethod(B, "s"); return w(a); });
probe(func(): any { return c(a); });
io.println([v is reflect.staticMethod(A, "s"), A.s is A.s, A.s is v]);
`
	want := "<func s> <func s> func\n" +
		"[\"i\", \"s\", \"b\", \"i\"]\n" +
		"RuntimeError: no matching overload for A.s\n" +
		"RuntimeError: no matching overload for B.s\n" +
		"RuntimeError: no matching overload for C.s\n" +
		"[true, true, false]\n"
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
