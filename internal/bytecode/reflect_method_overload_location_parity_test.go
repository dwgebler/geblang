package bytecode_test

import "testing"

func TestParityReflectLocationOverloadedMethods(t *testing.T) {
	dir := writeParityModules(t, map[string]string{
		"rmol_donor.gb": `module rmol_donor;
export class Widget {
    func draw(int x): int { return x; }
    func draw(string x): string { return x; }
    func size(): int { return 1; }
    static func create(int x): int { return x; }
    static func create(string x): string { return x; }
    static func blank(): int { return 0; }
}
`,
	})
	source := `import io;
import reflect;
import rmol_donor as donor;
func tag(any fn): any { return fn; }
class A {
    func m(int x): int { return x; }
    func m(string x): string { return x; }
    func one(): int { return 1; }
    @tag
    static func s(int x): int { return x; }
    @tag
    static func s(string x): string { return x; }
    static func s1(): int { return 1; }
    func own(): any { return reflect.location(this.m); }
}
class Sub extends A {}
class Panel extends donor.Widget {}
any a = A();
any cls = A;
io.println(reflect.location(a.m));
io.println(a.own());
io.println(reflect.location(Sub().m));
io.println(reflect.location(reflect.method(A, "m")));
io.println(reflect.location(reflect.method(cls, "m")));
io.println(reflect.location(reflect.method(a, "m")));
io.println(reflect.location(A.s));
io.println(reflect.location(Sub.s));
io.println(reflect.location(reflect.staticMethod(cls, "s")));
io.println(reflect.location(donor.Widget().draw));
io.println(reflect.location(Panel().draw));
io.println(reflect.location(reflect.method(donor.Widget, "draw")));
io.println(reflect.location(donor.Widget.create));
io.println(reflect.location(reflect.staticMethod(donor.Widget, "create")));
io.println(reflect.location(a.one));
io.println(reflect.location(reflect.method(A, "one")));
io.println(reflect.location(A.s1));
io.println(reflect.location(Panel().size));
io.println(reflect.location(donor.Widget.blank));
`
	want := `null
null
null
null
null
null
null
null
null
null
null
null
null
null
{"column": 5, "line": 8, "module": ""}
{"column": 5, "line": 8, "module": ""}
{"column": 12, "line": 13, "module": ""}
{"column": 5, "line": 5, "module": "rmol_donor"}
{"column": 12, "line": 8, "module": "rmol_donor"}
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != want {
		t.Fatalf("evaluator:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm:\n%s\nwant:\n%s", vm, want)
	}
}
