package bytecode_test

import "testing"

const rawCallBindingSource = `import io;
import reflect;
class P {}
class Q {}
class Box<T> {
    func Box(any seed = null) {}
    func take(T v): T { return v; }
    func gen<U>(U u): string { return "${typeof(u)}"; }
}
class Typed<T> {
    func Typed(T v) {}
    func take(T v): T { return v; }
}
let b = Box();
io.println("${typeof(b.take(P()))}");
io.println(reflect.typeBindings(b));
io.println("${typeof(b.take(Q()))}");
io.println(b.gen(1));
io.println(reflect.typeBindings(b));
let t = Typed(P());
io.println(reflect.typeBindings(t));
try { t.take(Q()); } catch (TypeError e) { io.println(e.message); }
Box<P> declared = Box();
try { declared.take(Q()); } catch (TypeError e) { io.println(e.message); }
`

func TestParityRawInstanceNeverBindsFromCalls(t *testing.T) {
	ev, vm := parityOutputs(t, rawCallBindingSource)
	want := "P\n{}\nQ\nint\n{}\n{\"T\": \"P\"}\nTyped.take expects P for parameter 'v', got Q\nBox.take expects P for parameter 'v', got Q\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

const renamedTypeParamSource = `import io;
import reflect;
class P {}
class Box<T> {
    func get(any v): T { return v as T; }
    func ret(any v): T { return v; }
    func take(T v): T { return v; }
}
class SubX<X> extends Box<X> {}
class Deep<Y> extends SubX<Y> {}
class Pair<A, B> extends Box<B> {}
func show(func f): void {
    try { io.println("${typeof(f())}"); } catch (TypeError e) { io.println(e.message); }
}
show(func(): any { return SubX().get(P()); });
show(func(): any { return SubX().ret(P()); });
show(func(): any { return Deep().take(P()); });
show(func(): any { return Pair().ret(P()); });
show(func(): any { return SubX<int>().get(P()); });
show(func(): any { return Deep<int>().take(P()); });
show(func(): any { return Pair<P, int>().get(P()); });
show(func(): any { return Pair<int, P>().get(P()); });
io.println(reflect.typeBindings(SubX()));
io.println(reflect.typeBindings(Deep<int>()));
io.println(reflect.typeBindings(Pair<string, int>()));
`

func TestParityRenamedTypeParametersResolveThroughChain(t *testing.T) {
	ev, vm := parityOutputs(t, renamedTypeParamSource)
	want := "P\nP\nP\nP\ncannot cast P to int\nBox.take expects int for parameter 'v', got P\ncannot cast P to int\nP\n" +
		"{}\n{\"T\": \"int\", \"X\": \"int\", \"Y\": \"int\"}\n{\"A\": \"string\", \"B\": \"int\", \"T\": \"int\"}\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestParityRenamedTypeParametersAcrossModules(t *testing.T) {
	dir := writeParityModules(t, map[string]string{"rename_base.gb": `module rename_base;
export class Box<T> {
    func get(any v): T { return v as T; }
    func ret(any v): T { return v; }
    func take(T v): T { return v; }
}
export class SubX<X> extends Box<X> {}
`})
	source := `import io;
import reflect;
import rename_base as rb;
class P {}
class Deep<Y> extends rb.SubX<Y> {}
class Mid<W> extends rb.Box<W> {}
func show(func f): void {
    try { io.println("${typeof(f())}"); } catch (TypeError e) { io.println(e.message); }
}
show(func(): any { return rb.SubX().get(P()); });
show(func(): any { return Deep().ret(P()); });
show(func(): any { return Mid().get(P()); });
show(func(): any { return rb.SubX<int>().get(P()); });
show(func(): any { return Deep<int>().take(P()); });
show(func(): any { return Mid<int>().ret(P()); });
io.println(reflect.typeBindings(Deep<int>()));
let raw = rb.Box();
raw.take(P());
io.println(reflect.typeBindings(raw));
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "P\nP\nP\ncannot cast P to int\nBox.take expects int for parameter 'v', got P\nBox.ret expects int return, got P\n" +
		"{\"T\": \"int\", \"X\": \"int\", \"Y\": \"int\"}\n{}\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
