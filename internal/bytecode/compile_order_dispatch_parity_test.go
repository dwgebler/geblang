package bytecode_test

import "testing"

func TestParityOverrideDeclaredAfterTypedCaller(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
class A { func who(): string { return "A"; } }
func show(A a): string { return a.who(); }
func total(A a): int { return a.n() + 1; }
class B extends A {
    func who(): string { return "B"; }
}
class A2 extends B {}
class C extends A2 { func n(): int { return 41; } }
A x = B();
io.println(show(B()));
io.println(show(C()));
io.println(x.who());
io.println(total(C()));
`)
	want := "B\nB\nB\n42\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityOverrideDeclaredAfterCallInClassBody(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
class A {
    func who(): string { return "A"; }
    func greet(): string { return "hi " + this.who(); }
    func viaOther(A other): string { return other.who(); }
}
class B extends A { func who(): string { return "B"; } }
io.println(B().greet());
io.println(A().viaOther(B()));
`)
	want := "hi B\nB\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityOverloadDeclaredLaterInClassBody(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
class A {
    func get(int x): string { return "int"; }
    func run(any v): string { A other = A(); return other.get(v); }
    func get(string s): string { return "string"; }
}
io.println(A().run("s"));
io.println(A().run(1));
`)
	want := "string\nint\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityIntLiteralOverloadAddedBySubclassDeclaredLater(t *testing.T) {
	ev, vm := parityOutputs(t, `import io;
class A { func f(float x): string { return "A.float"; } }
func show(A a): string { return a.f(1); }
class B extends A { func f(int x): string { return "B.int"; } }
io.println(show(B()));
io.println(show(A()));
`)
	want := "B.int\nA.float\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityImporterOverrideOfExportedClassMethod(t *testing.T) {
	dir := writeParityModules(t, map[string]string{
		"orderdonor.gb": `module orderdonor;
export class A {
    func who(): string { return "A"; }
    func scale(float x): string { return "A.float"; }
}
export func show(A a): string { return a.who() + " " + a.scale(1); }
`,
	})
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import orderdonor;
class B extends orderdonor.A {
    func who(): string { return "B"; }
    func scale(int x): string { return "B.int"; }
}
io.println(orderdonor.show(B()));
io.println(orderdonor.show(orderdonor.A()));
`)
	want := "B B.int\nA A.float\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
