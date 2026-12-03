package bytecode_test

import "testing"

func TestParityBuiltinErrorClassValues(t *testing.T) {
	donor := `module becdonor;
import reflect;
export class LibErr extends ValueError { }
export func build(any cls, string m): any { return cls(m); }
export func buildNamed(any cls, string m): any { return cls(message: m); }
export func buildSpread(any cls, list<any> args): any { return cls(...args); }
export func pick(): any { return TypeError; }
export func byName(string n): any { return reflect.class(n); }
`
	main := `import io;
import reflect;
import becdonor;
from becdonor import LibErr;
class AppErr extends RuntimeError { }
func attempt(callable f): string {
    try { return "${f()}"; } catch (Error e) { return "${typeof(e)}: ${e.message}"; }
    return "";
}
any c = RuntimeError;
io.println([typeof(c), "${c}", c("a").message, c(message: "b").message, c(...["d"]).message, c(...{"message": "e"}).message]);
io.println([c("x") instanceof RuntimeError, c == RuntimeError, c != Error, reflect.class("RuntimeError") == c, reflect.className(c), reflect.parent(TimeoutError)]);
io.println([attempt(func(): any { return c("a", "b"); }), attempt(func(): any { return c(1); }), attempt(func(): any { return c(nope: "x"); })]);
io.println([becdonor.build(TlsError, "t").message, becdonor.buildNamed(IOError, "i").message, becdonor.buildSpread(ParseError, ["p"]).message, becdonor.pick() == TypeError, becdonor.byName("TypeError") == TypeError, becdonor.byName("LibErr") == LibErr]);
set<any> s = {RuntimeError, c, Error, becdonor.pick(), TypeError};
dict<any, string> d = {RuntimeError: "r"};
io.println([s.length(), d[reflect.class("RuntimeError")], Error in d]);
try { throw c("caught"); } catch (RuntimeError e) { io.println(e.message); }
io.println([reflect.methods(c), reflect.fields(c), reflect.decorators(c), reflect.method(c, "x"), reflect.parentClass(AppErr), AppErr("u") instanceof RuntimeError]);
io.println([attempt(func(): any { return reflect.function("RuntimeError"); }), attempt(func(): any { return RuntimeError.nope; }), attempt(func(): any { return RuntimeError.nope(); })]);
try { c.x = 1; } catch (Error e) { io.println(e.message); }
`
	want := "[RuntimeError, \"<class RuntimeError>\", \"a\", \"b\", \"d\", \"e\"]\n" +
		"[true, true, true, true, \"RuntimeError\", \"IOError\"]\n" +
		"[\"RuntimeError: RuntimeError expects zero or one argument\", \"RuntimeError: RuntimeError message must be string\", \"RuntimeError: RuntimeError has no parameter nope\"]\n" +
		"[\"t\", \"i\", \"p\", true, true, true]\n" +
		"[3, \"r\", false]\n" +
		"caught\n" +
		"[[], [], [], null, <class RuntimeError>, true]\n" +
		"[\"RuntimeError: reflect.function \\\"RuntimeError\\\" is class, not function\", \"RuntimeError: unknown static member RuntimeError.nope\", \"RuntimeError: unknown static method RuntimeError.nope\"]\n" +
		"unknown static member RuntimeError.x\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"becdonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
