package bytecode_test

import "testing"

const boundReturnMessageSource = `import io;
interface Holder<T> {
    func back(any x): T { return x; }
    func backNullable(any x): ?T { return x; }
}
interface Titled<A> extends Holder<A> {}
class IntH implements Holder<int> {}
class Raw<T> implements Holder<T> {}
class ViaTitled implements Titled<string> {}
class Box<T> {
    func get(any v): T { return v; }
    func shadow<T>(any v): T { return v; }
    func viaClosure(any v): T {
        let f = func(any x): T { return x; };
        return f(v);
    }
}
class IntBox extends Box<int> {}
func ident<T>(any x): T { return x; }
func attempt(func f): string {
    try { return "${f()}"; } catch (Error e) { return e.message; }
}
io.println(attempt(func(): any { return IntH().back("s"); }));
io.println(attempt(func(): any { return IntH().backNullable("s"); }));
io.println(attempt(func(): any { return Raw<int>().back("s"); }));
io.println(attempt(func(): any { return Raw().back("s"); }));
io.println(attempt(func(): any { return ViaTitled().back(1); }));
io.println(attempt(func(): any { return Box<int>().get("s"); }));
io.println(attempt(func(): any { return IntBox().get("s"); }));
io.println(attempt(func(): any { return Box().get("s"); }));
io.println(attempt(func(): any { return Box<int>().shadow<string>(1); }));
io.println(attempt(func(): any { return Box<int>().viaClosure("s"); }));
io.println(attempt(func(): any { return ident<int>("s"); }));
`

func TestParityBoundReturnChecksNameTheBoundType(t *testing.T) {
	ev, vm := parityOutputs(t, boundReturnMessageSource)
	want := "IntH.back expects int return, got string\n" +
		"IntH.backNullable expects ?int return, got string\n" +
		"Raw.back expects int return, got string\n" +
		"s\n" +
		"ViaTitled.back expects string return, got int\n" +
		"Box.get expects int return, got string\n" +
		"Box.get expects int return, got string\n" +
		"s\n" +
		"Box.shadow expects string return, got int\n" +
		"<closure> expects int return, got string\n" +
		"ident expects int return, got string\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityImportedBoundReturnChecksNameTheBoundType(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"brdonor.gb": `module brdonor;
export interface Holder<T> {
    func back(any x): T { return x; }
}
export class IntHolder implements Holder<int> {}
export class Box<T> {
    func get(any v): T { return v; }
}
`})
	source := `import io;
import brdonor;
class LocalHolder implements brdonor.Holder<int> {}
class LocalRaw implements brdonor.Holder {}
func attempt(func f): string {
    try { return "${f()}"; } catch (Error e) { return e.message; }
}
io.println(attempt(func(): any { return LocalHolder().back("s"); }));
io.println(attempt(func(): any { return LocalRaw().back("s"); }));
io.println(attempt(func(): any { return brdonor.IntHolder().back("s"); }));
io.println(attempt(func(): any { return brdonor.Box<int>().get("s"); }));
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "LocalHolder.back expects int return, got string\n" +
		"s\n" +
		"IntHolder.back expects int return, got string\n" +
		"Box.get expects int return, got string\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
