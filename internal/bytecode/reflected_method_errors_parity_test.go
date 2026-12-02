package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const reflectedMethodErrorsDonor = `module g4donor;
export class Remote {
    func m(int x, int y): int { return x + y; }
    static func s(int x, int y): int { return x + y; }
}
`

const reflectedMethodErrorsSource = `import io;
import reflect;
from g4donor import Remote;
class Base {
    func m(int x, int y): int { return x + y; }
    func ov(int x): int { return x; }
    func ov(string s): string { return s; }
    static func s(int x, int y): int { return x + y; }
}
class Sub extends Base {}
class RSub extends Remote {}
func show(string label, any fn): void {
    try { fn(); io.println(label + ": ok"); } catch (Error e) { io.println(label + ": " + e.message); }
}
any bad = "no";
show("value type", func(): void { let f = Base().m; f(1, bad); });
show("value missing", func(): void { let f = Base().m; f(1); });
show("bound type", func(): void { let f = reflect.method(Base(), "m"); f(1, bad); });
show("bound missing", func(): void { let f = reflect.method(Base(), "m"); f(1); });
show("bound extra", func(): void { let f = reflect.method(Base(), "m"); f(1, 2, 3); });
show("bound named missing", func(): void { let f = reflect.method(Base(), "m"); f(x: 1); });
show("unbound type", func(): void { let f = reflect.method(Base, "m"); f(Base(), 1, bad); });
show("unbound missing", func(): void { let f = reflect.method(Base, "m"); f(Base(), 1); });
show("unbound extra", func(): void { let f = reflect.method(Base, "m"); f(Base(), 1, 2, 3); });
show("inherited missing", func(): void { let f = reflect.method(Sub(), "m"); f(1); });
show("inherited unbound missing", func(): void { let f = reflect.method(Sub, "m"); f(Sub(), 1); });
show("overloaded", func(): void { let f = reflect.method(Base(), "ov"); f(1.5); });
show("inherited overloaded", func(): void { let f = reflect.method(Sub(), "ov"); f(1.5); });
show("static type", func(): void { let f = reflect.staticMethod(Base, "s"); f(1, bad); });
show("static missing", func(): void { let f = reflect.staticMethod(Base, "s"); f(1); });
show("remote type", func(): void { let f = reflect.method(Remote(), "m"); f(1, bad); });
show("remote missing", func(): void { let f = reflect.method(Remote(), "m"); f(1); });
show("remote unbound missing", func(): void { let f = reflect.method(Remote, "m"); f(Remote(), 1); });
show("remote static missing", func(): void { let f = reflect.staticMethod(Remote, "s"); f(1); });
show("remote subclass missing", func(): void { let f = reflect.method(RSub(), "m"); f(1); });
io.println(reflect.method(Sub(), "ov")("s"));
io.println(reflect.method(Remote(), "m")(y: 2, x: 5));
`

func TestParityReflectedMethodArgumentErrorsMatchDirectCalls(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "g4donor.gb"), []byte(reflectedMethodErrorsDonor), 0o644); err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, reflectedMethodErrorsSource)
	want := "value type: Base.m expects int for parameter 'y', got string\n" +
		"value missing: Base.m missing argument y\n" +
		"bound type: Base.m expects int for parameter 'y', got string\n" +
		"bound missing: Base.m missing argument y\n" +
		"bound extra: Base.m expects at most 2 arguments, got 3\n" +
		"bound named missing: Base.m missing argument y\n" +
		"unbound type: Base.m expects int for parameter 'y', got string\n" +
		"unbound missing: Base.m missing argument y\n" +
		"unbound extra: Base.m expects at most 2 arguments, got 3\n" +
		"inherited missing: Base.m missing argument y\n" +
		"inherited unbound missing: Base.m missing argument y\n" +
		"overloaded: no matching overload for Base.ov\n" +
		"inherited overloaded: no matching overload for Sub.ov\n" +
		"static type: Base.s expects int for parameter 'y', got string\n" +
		"static missing: Base.s missing argument y\n" +
		"remote type: Remote.m expects int for parameter 'y', got string\n" +
		"remote missing: Remote.m missing argument y\n" +
		"remote unbound missing: Remote.m missing argument y\n" +
		"remote static missing: Remote.s missing argument y\n" +
		"remote subclass missing: Remote.m missing argument y\n" +
		"s\n7\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
