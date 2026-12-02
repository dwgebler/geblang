package bytecode_test

import (
	"strings"
	"testing"
)

const reflectFunctionMethodDonor = `module rfmdonor;
export func twice(func f): func {
    return func(any ...args): any { return f(...args) * 2; };
}
export class Counter {
    func add(int x, int y = 1): int { return x + y; }
    @twice
    func dec(int a): int { return a; }
    static func s(int y): int { return y * 3; }
}
export enum Tone {
    Low;
    func level(): int { return 1; }
}
`

func TestReflectFunctionAcceptsMethodValuesOnBothBackends(t *testing.T) {
	source := `import io;
import reflect;
import rfmdonor as d;
func twice(func f): func {
    return func(any ...args): any { return f(...args) * 2; };
}
class C {
    func add(int x): int { return x; }
    func over(int a): int { return a; }
    func over(string a): string { return a; }
    @twice
    func dec(int a): int { return a; }
    static func s(int y): int { return y; }
}
class K extends d.Counter {}
enum E { A; func m(): int { return 1; } }
io.println(reflect.function(reflect.method(C(), "add")));
io.println(reflect.function(reflect.method(C(), "add"))(4));
io.println(reflect.function(reflect.method(C, "add"))(C(), 5));
io.println(reflect.function(reflect.method(C(), "over"))("o"));
io.println(reflect.decorators(reflect.function(reflect.method(C(), "dec")))[0]["name"]);
io.println(reflect.returnType(reflect.function(reflect.method(E.A, "m"))));
io.println(reflect.function(reflect.method(E.A, "m"))());
io.println(reflect.function(C.s)(6));
io.println(reflect.function(reflect.method(K(), "add"))(1, 2));
io.println(reflect.function(reflect.method(d.Tone.Low, "level")));
io.println(reflect.function(d.Counter.s)(2));
try { reflect.function(reflect.method(C, "s")); } catch (Error e) { io.println(e.message); }
`
	ev, vm := parityModuleOutputs(t, map[string]string{"rfmdonor.gb": reflectFunctionMethodDonor}, source)
	want := strings.Join([]string{
		"<func add>", "4", "5", "o", "twice", "int", "1", "6", "3", "<func level>", "6",
		"reflect.function expects function, got null",
	}, "\n") + "\n"
	if ev != vm || ev != want {
		t.Fatalf("evaluator=%q\nvm=%q\nwant=%q", ev, vm, want)
	}
}
