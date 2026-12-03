package bytecode_test

import "testing"

func TestParityReflectParentClassReachesBuiltinErrors(t *testing.T) {
	donor := `module rpcbdonor;
import reflect;
export class ModErr extends ValueError { }
export class ModErr2 extends ModErr { }
export func parentOf(): list<any> {
    return [reflect.parentClass(ModErr) == ValueError, reflect.parentClass(ValueError) == Error, reflect.parentClass(Error)];
}
`
	main := `import io;
import reflect;
import rpcbdonor;
from rpcbdonor import ModErr;
class AppErr extends RuntimeError {
    func hint(): string { return "h"; }
}
class AppErr2 extends AppErr { }
class Plain { }
func walk(any c): list<any> {
    list<any> out = [];
    any cur = c;
    while (cur != null) {
        out.push([reflect.className(cur), reflect.methods(cur), reflect.interfaces(cur), reflect.fields(cur, inherited: true), reflect.staticMethods(cur), reflect.constructors(cur), reflect.isBuiltin(cur)]);
        cur = reflect.parentClass(cur);
    }
    return out;
}
io.println([reflect.parentClass(AppErr) == RuntimeError, reflect.parentClass(AppErr) is RuntimeError, reflect.parentClass(RuntimeError) == Error, reflect.parentClass(TimeoutError) == IOError, reflect.parentClass(Error), reflect.parentClass(FatalError), reflect.parentClass(Plain)]);
io.println(walk(AppErr2));
io.println(walk(rpcbdonor.ModErr2));
io.println([reflect.parentClass(ModErr) == ValueError, rpcbdonor.parentOf()]);
`
	want := "[true, true, true, true, null, null, null]\n" +
		"[[\"AppErr2\", [], [], [], [], [], false], [\"AppErr\", [\"hint\"], [], [], [], [], false], [\"RuntimeError\", [], [], [], [], [], true], [\"Error\", [], [], [], [], [], true]]\n" +
		"[[\"ModErr2\", [], [], [], [], [], false], [\"ModErr\", [], [], [], [], [], false], [\"ValueError\", [], [], [], [], [], true], [\"Error\", [], [], [], [], [], true]]\n" +
		"[true, [true, true, null]]\n"
	ev, vm := parityModuleOutputs(t, map[string]string{"rpcbdonor.gb": donor}, main)
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
