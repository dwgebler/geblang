package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func writeReflectGenericModules(t *testing.T, dir string) {
	t.Helper()
	files := map[string]string{
		"rgapp/types.gb": `module rgapp.types;
export class Pair<V, K> {}
export class Plain {}
export class Holder<T implements string | int> {}
export class Item {}
export class CursorPage<T> {}
export interface Store<T, ID> {
    func get(ID id): ?T;
}
export interface Named {
    func name(): string;
}
export enum Level: int {
    Low = 1,
    High = 2
}
export enum Tag: string {
    Hot = "hot",
    Cold = "cold"
}
export enum Shape {
    Circle(float),
    Rect(float, list<Item>),
    Dot
}
enum Secret {
    A
}
`,
		"rgbase.gb": `module rgbase;
import rgapp.types as g;
from rgapp.types import Pair as Duo, Level, Shape as Form;
export class Page<T> extends g.CursorPage<T> {}
export class Listing extends g.CursorPage<g.Item> {}
export class Nested extends Duo<list<g.Item>, dict<string, ?g.Item>> {}
export class Root {}
export class Leaf<X> extends Root {}
export func handler(Level l): Form {
    return Form.Dot;
}
`,
		"rgchild.gb": `module rgchild;
import rgbase;
export class Final extends rgbase.Page<string> {}
`,
	}
	for name, source := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReflectTypeParameters_DeclaredOrderAcrossModules(t *testing.T) {
	dir := t.TempDir()
	writeReflectGenericModules(t, dir)
	source := `import io;
import reflect;
import rgapp.types as g;
import rgbase;
import rgchild;
from rgapp.types import Pair as Duo;

class Local<A, B, C> {}
class Sub<Z> extends g.Pair<Z, int> {}
interface Repo<E, I> extends g.Store<E, I> {}
class Err extends RuntimeError {}

io.println(reflect.typeParameters(g.Pair));
io.println(reflect.typeParameters(Duo));
io.println(reflect.typeParameters(g.Pair<int, string>()));
io.println(reflect.typeParameters(g.Plain));
io.println(reflect.typeParameters(g.Holder));
io.println(reflect.typeParameters(g.Store));
io.println(reflect.typeParameters(Repo));
io.println(reflect.typeParameters(Local));
io.println(reflect.typeParameters(Local<int, int, int>()));
io.println(reflect.typeParameters(Sub));
io.println(reflect.typeParameters(rgbase.Page));
io.println(reflect.typeParameters(rgbase.Listing));
io.println(reflect.typeParameters(rgbase.Leaf));
io.println(reflect.typeParameters(rgchild.Final));
io.println(reflect.typeParameters(rgchild.Final()));
io.println(reflect.typeParameters(Err));
io.println(reflect.typeParameters(Err("x")));
io.println(reflect.typeParameters(RuntimeError));
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `["V", "K"]
["V", "K"]
["V", "K"]
[]
["T"]
["T", "ID"]
["E", "I"]
["A", "B", "C"]
["A", "B", "C"]
["Z"]
["T"]
[]
["X"]
[]
[]
[]
[]
[]
`
	if vm != want {
		t.Fatalf("got:\n%s\nwant:\n%s", vm, want)
	}
}

func TestReflectTypeParameters_RejectsOtherValues(t *testing.T) {
	source := `import io;
import reflect;
enum Color { Red }
func fn(): void {}
func show(any f): void {
    try {
        io.println(f());
    } catch (Error e) {
        io.println(e.message);
    }
}
show(() => reflect.typeParameters(5));
show(() => reflect.typeParameters(Color));
show(() => reflect.typeParameters(Color.Red));
show(() => reflect.typeParameters(fn));
show(() => reflect.typeParameters("Box"));
`
	ev, vm := parityOutputsStdlib(t, source)
	if ev != vm {
		t.Fatalf("evaluator/VM diverge:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "reflect.typeParameters expects class or interface, got int\n" +
		"reflect.typeParameters expects class or interface, got Color\n" +
		"reflect.typeParameters expects class or interface, got Color\n" +
		"reflect.typeParameters expects class or interface, got func\n" +
		"reflect.typeParameters expects class or interface, got string\n"
	if vm != want {
		t.Fatalf("got:\n%s\nwant:\n%s", vm, want)
	}
}
