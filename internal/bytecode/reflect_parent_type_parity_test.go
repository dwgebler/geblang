package bytecode_test

import "testing"

func TestReflectParentType_WrittenClauseAcrossModules(t *testing.T) {
	dir := t.TempDir()
	writeReflectGenericModules(t, dir)
	source := `import io;
import reflect;
import test;
import rgapp.types as g;
import rgbase;
import rgchild;

class Local<A> {}
class Sub<Z> extends g.Pair<Z, int> {}
class Mine extends Local<list<g.Item>> {}
class Plain extends Local {}
class Err extends RuntimeError {}
class Suite extends test.Test {}

io.println(reflect.parentType(rgbase.Page));
io.println(reflect.parentType(rgbase.Listing));
io.println(reflect.parentType(rgbase.Nested));
io.println(reflect.parentType(rgbase.Leaf));
io.println(reflect.parentType(rgbase.Root));
io.println(reflect.parentType(rgchild.Final));
io.println(reflect.parentType(rgchild.Final()));
io.println(reflect.parentType(Sub));
io.println(reflect.parentType(Sub<string>()));
io.println(reflect.parentType(Mine));
io.println(reflect.parentType(Plain));
io.println(reflect.parentType(Local));
io.println(reflect.parentType(Err));
io.println(reflect.parentType(Err("x")));
io.println(reflect.parentType(Suite));
io.println(reflect.parentType(RuntimeError));
io.println(reflect.parentType(Error));
io.println(reflect.resolveClass(rgbase.Listing, "g.CursorPage") == g.CursorPage);
io.println(reflect.resolveClass(rgbase.Nested, "Duo") == g.Pair);
io.println(reflect.resolveClass(rgchild.Final, "rgbase.Page") == rgbase.Page);
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `g.CursorPage<T>
g.CursorPage<g.Item>
Duo<list<g.Item>, dict<string, ?g.Item>>
Root
null
rgbase.Page<string>
rgbase.Page<string>
g.Pair<Z, int>
g.Pair<Z, int>
Local<list<g.Item>>
Local
null
RuntimeError
RuntimeError
test.Test
Error
null
true
true
true
`
	if vm != want {
		t.Fatalf("got:\n%s\nwant:\n%s", vm, want)
	}
}

func TestReflectParentType_RejectsNonClasses(t *testing.T) {
	source := `import io;
import reflect;
enum Color { Red }
interface Named {}
func fn(): void {}
func show(any f): void {
    try {
        io.println(f());
    } catch (Error e) {
        io.println(e.message);
    }
}
show(() => reflect.parentType(5));
show(() => reflect.parentType(Color));
show(() => reflect.parentType(Named));
show(() => reflect.parentType(fn));
`
	ev, vm := parityOutputsStdlib(t, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "reflect.parentType expects class, got int\n" +
		"reflect.parentType expects class, got Color\n" +
		"reflect.parentType expects class, got interface\n" +
		"reflect.parentType expects class, got func\n"
	if vm != want {
		t.Fatalf("got:\n%s\nwant:\n%s", vm, want)
	}
}
