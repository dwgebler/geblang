package bytecode_test

import "testing"

func TestParityTypeParamValue_InterfaceAndEnumBindingsGiveTheType(t *testing.T) {
	// Arrange
	modules := map[string]string{
		"shapes.gb": `module shapes;
import reflect;
export interface Shape { func area(): int; }
export interface Holder<V> { func get(): V; }
export enum Color { RED; GREEN; }
export class Sq implements Shape { func area(): int { return 1; } }
export func give<T>(): any { return T; }
export func same<T>(T x, any other): bool { return T == other; }
export func cases<T>(): any { return reflect.enumCases(T); }
`,
	}
	main := `import io;
import shapes;
from shapes import Shape, Color as Hue;
interface Local { func f(): int; }
enum Dir { UP; DOWN; }
class L1 implements Local { func f(): int { return 1; } }
func give<T>(): any { return T; }
func held<T>(T x): any { let v = T; return v; }
func show(any v): string { return "${v}"; }
func pass<T>(): string { return show(T); }
func outer<U>(U x): any { return give<U>(); }
func viaClosure<T>(): any { let f = func(): any { return T; }; return f(); }
func name<T>(): string { return "${T.type}"; }
func attempt(func(): any f): string {
    try { return "${f()}"; } catch (TypeError e) { return e.message; }
}
func make<T>(): any { return T(); }
class Box<T> { func kind(): any { return T; } }
io.println("${give<Local>()} ${held(Dir.UP)} ${pass<Shape>()} ${give<Hue>()}");
io.println([give<Local>() == Local, held(Dir.UP) == Dir, give<Shape>() == shapes.Shape, give<Hue>() == shapes.Color, give<Local>() == Dir]);
io.println([shapes.give<Local>() == Local, shapes.give<Dir>() == Dir, shapes.same(Dir.UP, Dir), shapes.same(Hue.RED, Hue)]);
io.println("${outer(Dir.UP)} ${outer<Local>(L1())} ${viaClosure<Dir>()} ${viaClosure<Shape>()} ${Box<Dir>().kind()}");
io.println("${name<Local>()} ${name<Dir>()} ${name<Hue>()} ${typeof(give<Local>())} ${typeof(give<Dir>())}");
io.println(shapes.cases<Dir>());
io.println(shapes.cases<Hue>());
io.println(held(Dir.UP).DOWN);
io.println(attempt(func(): any { return make<Local>(); }));
io.println(attempt(func(): any { return make<Dir>(); }));
io.println(attempt(func(): any { return give<shapes.Holder<int>>(); }));
io.println(attempt(func(): any { return give<list<Local>>(); }));
io.println(attempt(func(): any { return give<?Dir>(); }));
io.println(attempt(func(): any { return give<Local|Dir>(); }));
`
	want := "<interface Local> <enum Dir> <interface Shape> <enum Color>\n" +
		"[true, true, true, true, false]\n" +
		"[true, true, true, true]\n" +
		"<enum Dir> <interface Local> <enum Dir> <interface Shape> <enum Dir>\n" +
		"Local Dir Color interface Dir\n" +
		"[{\"fields\": [], \"name\": \"UP\", \"value\": null}, {\"fields\": [], \"name\": \"DOWN\", \"value\": null}]\n" +
		"[{\"fields\": [], \"name\": \"RED\", \"value\": null}, {\"fields\": [], \"name\": \"GREEN\", \"value\": null}]\n" +
		"Dir.DOWN\n" +
		"type parameter T is bound to Local, which is not a class\n" +
		"type parameter T is bound to Dir, which is not a class\n" +
		"<interface Holder>\n" +
		"type parameter T is bound to list<Local>, which is not a class\n" +
		"type parameter T is bound to ?Dir, which is not a class\n" +
		"type parameter T is bound to Local | Dir, which is not a class\n"

	// Act
	eval, vm := parityModuleOutputs(t, modules, main)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
