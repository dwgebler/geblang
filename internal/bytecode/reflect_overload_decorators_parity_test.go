package bytecode_test

import "testing"

func TestParityReflectOverloadedMethodDecorators(t *testing.T) {
	source := `import io;
import reflect;
func tagA(any f): any { return f; }
func tagB(any f): any { return f; }
class A {
    @tagA func m(int x): string { return "i"; }
    @tagB func m(string x): string { return "s"; }
    @tagA static func s(int x): string { return "i"; }
    @tagB static func s(string x): string { return "s"; }
}
class Adds extends A {
    @tagB func m(bool b): string { return "b"; }
}
class U {
    func m(int x): string { return "i"; }
    @tagB func m(string x): string { return "s"; }
}
func names(list<any> ds): list<string> { return ds.map(func(any d): string { return "${d["name"]}/${d["overload"]}"; }); }
io.println(names(reflect.decorators(reflect.method(A(), "m"))));
io.println(names(reflect.decorators(reflect.method(A, "m"))));
io.println(names(reflect.decorators(A().m)));
io.println(names(reflect.decorators(reflect.staticMethod(A, "s"))));
io.println(names(reflect.decorators(A.s)));
io.println(names(reflect.decorators(reflect.method(Adds, "m"))));
io.println(names(reflect.decorators(reflect.method(U(), "m"))));
io.println([reflect.hasDecorator(reflect.method(A, "m"), "tagB"), reflect.hasDecorator(reflect.method(U, "m"), "tagB")]);
`
	want := "[\"tagA/0\"]\n[\"tagA/0\"]\n[\"tagA/0\"]\n[\"tagA/0\"]\n[\"tagA/0\"]\n[\"tagB/0\"]\n[]\n[false, false]\n"
	ev, vm := parityOutputs(t, source)
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
