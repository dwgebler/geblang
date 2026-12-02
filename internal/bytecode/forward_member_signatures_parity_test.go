package bytecode_test

import "testing"

func TestParityStaticOverloadsDeclaredAfterTheirCaller(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
class A {
    static func make(float x): string { return "float"; }
    static func viaStatic(): string { return A.make(1) + " " + A.make("s"); }
    static func make(int x): string { return "int"; }
    static func make(string s): string { return "string"; }
    static func viaLater(): string { return A.later(1); }
    static func later(float x): string { return "later ${x}"; }
}
io.println(A.viaStatic());
io.println(A.viaLater());
`)
	want := "int string\nlater 1\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityConstructorsDeclaredAfterTheirCaller(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
func build(): A { return A(1); }
func named(): P { return P(s: "named"); }
class A {
    float x;
    func A(float x) { this.x = x; }
    static func viaCtor(): A { return A(1); }
    func A(int x) { this.x = (x * 10) as float; }
}
class P {
    string s;
    static func make(): P { return P(s: "static"); }
    func P(string s) { this.s = s; }
}
io.println(build().x);
io.println(A.viaCtor().x);
io.println(named().s + " " + P.make().s);
`)
	want := "10\n10\nnamed static\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityParentAndGenericsDeclaredAfterTheirCaller(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
func describe(): string { return "${id(1)} ${Box<int>(2).get()} ${Box(3).get()}"; }
func id<T>(T x): T { return x; }
class Child extends Base {
    func who(): string { return "Child<" + parent.who() + ">"; }
}
class Base { func who(): string { return "Base"; } }
class Box<T> {
    T v;
    func Box(T v) { this.v = v; }
    func get(): T { return this.v; }
}
io.println(Child().who());
io.println(describe());
`)
	want := "Child<Base>\n1 2 3\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
