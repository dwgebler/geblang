package bytecode_test

import "testing"

const reflectUnboundSource = `import io;
import reflect;
func tag(any fn, string label): any { return fn; }
/** Adds one. */
@tag("t")
func top(int x): int { return x + 1; }
func pick(int x): string { return "int ${x}"; }
func pick(string x): string { return "string ${x}"; }
class Base {
    int v = 1;
    /** Adds v. */
    func m(int y): int { return this.v + y; }
    func named(int a, int b = 5): int { return a * 10 + b; }
}
class Sub extends Base {
    func m(int y): int { return 100 + y; }
}
class Other {}
func attempt(any fn): string {
    try {
        return "${fn()}";
    } catch (Error e) {
        return "${typeof(e)}: ${e.message}";
    }
}
`

func TestParityReflectFunctionByNameIsCallable(t *testing.T) {
	source := reflectUnboundSource + `any f = reflect.function("top");
any v = top;
any g = reflect.function(v);
io.println("${f} ${typeof(f)} ${f(1)} ${reflect.doc(f)} ${reflect.decorators(f)[0]["name"]}");
io.println("${g} ${typeof(g)} ${g(2)}");
any p = reflect.function("pick");
io.println("${typeof(p)} ${p(1)} ${p("a")}");
`
	ev, vm := parityOutputs(t, source)
	want := "<func top> func 2 Adds one. tag\n<func top> func 3\nfunc int 1 string a\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityUnboundReflectMethodTakesReceiverFirst(t *testing.T) {
	source := reflectUnboundSource + `any m = reflect.method(Base, "m");
io.println("${m} ${typeof(m)} ${reflect.doc(m)} ${reflect.parameters(m).length()}");
io.println(attempt(() => m(Base(), 5)));
io.println(attempt(() => m(Sub(), 5)));
io.println(attempt(() => m(Other(), 5)));
io.println(attempt(() => m()));
io.println(attempt(() => reflect.method(Sub, "named")(Sub(), 1, b: 2)));
io.println(attempt(() => reflect.method(Sub, "m")(Base(), 1)));
`
	ev, vm := parityOutputs(t, source)
	want := "<func m> func Adds v. 1\n6\n105\n" +
		"TypeError: Base.m expects a Base instance as its first argument, got Other\n" +
		"TypeError: Base.m expects a Base instance as its first argument, got no arguments\n" +
		"12\n" +
		"TypeError: Sub.m expects a Sub instance as its first argument, got Base\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityImportedUnboundReflectMethod(t *testing.T) {
	donor := "module rudonor;\n/** Adds one. */\nexport func inc(int x): int { return x + 1; }\nexport class Counter {\n    int base = 10;\n    func add(int n, int extra = 0): int { return this.base + n + extra; }\n}\n"
	dir := writeParityModules(t, map[string]string{"rudonor.gb": donor})
	source := `import io;
import reflect;
import rudonor;
any f = reflect.function("rudonor.inc");
any add = reflect.method(rudonor.Counter, "add");
io.println("${f} ${f(1)} ${add} ${add(rudonor.Counter(), 3)} ${add(rudonor.Counter(), 3, extra: 2)}");
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "<func inc> 2 <func add> 13 15\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
