package bytecode_test

import "testing"

const reflectInterfaceDonor = `module shapelib;

import reflect;

/** Draws. */
export interface Drawable {
    func draw(): string;
}
export class Canvas {}
/** Hidden doc. */
interface Hidden {}

export func lookup(string name): any {
    return reflect.interface(name);
}
`

func TestParityReflectInterfaceLookup(t *testing.T) {
	main := `import io;
import reflect;
import shapelib as lib;
from shapelib import Drawable;
from shapelib import Drawable as Pen;

/** Local doc. */
interface Local extends Pen {}
class Dog {}
enum Color { Red }
func helper(): int { return 1; }
let counter = 3;

func show(any v): void {
    io.println("${v} ${typeof(v)}");
}

func attempt(string n): void {
    try {
        show(reflect.interface(n));
    } catch (Error e) {
        io.println("error ${e.message}");
    }
}

show(reflect.interface("Local"));
show(reflect.interface("Drawable"));
show(reflect.interface("Pen"));
show(reflect.interface("lib.Drawable"));
show(reflect.interface("lib.Hidden"));
show(reflect.interface("Hidden"));
show(reflect.interface("shapelib.Hidden"));
show(reflect.interface("Missing"));
show(reflect.interface(Local));
io.println(reflect.interface("Pen") == Drawable);
io.println(reflect.doc(reflect.interface("Hidden")));
io.println(reflect.interfaceParents(reflect.interface("Local")));
io.println(lib.lookup("Hidden"));
io.println(lib.lookup("Local"));
for (string n in ["Local", "Pen", "lib.Drawable", "lib.Hidden", "Hidden", "Nope", "Dog", "Color", "helper", "counter", "lib", "RuntimeError", "lib.Canvas", "Dog.x"]) {
    attempt(n);
}
try { reflect.interface("Dog"); } catch (Error e) { io.println("lit ${e.message}"); }
try { reflect.interface("helper"); } catch (Error e) { io.println("lit ${e.message}"); }
try { reflect.interface("lib.Canvas"); } catch (Error e) { io.println("lit ${e.message}"); }
for (any v in [Dog, Dog(), 3, null]) {
    try { reflect.interface(v); } catch (Error e) { io.println("value ${e.message}"); }
}
func inner(): void {
    let local = Local;
    string n = "local";
    show(reflect.interface("local"));
    show(reflect.interface(n));
}
inner();
`
	ev, vm := parityModuleOutputs(t, map[string]string{"shapelib.gb": reflectInterfaceDonor}, main)
	want := `<interface Local> interface
<interface Drawable> interface
<interface Drawable> interface
<interface Drawable> interface
null null
<interface Hidden> interface
<interface Hidden> interface
null null
<interface Local> interface
true
Hidden doc.
["Drawable"]
<interface Hidden>
<interface Local>
<interface Local> interface
<interface Drawable> interface
<interface Drawable> interface
null null
<interface Hidden> interface
null null
error reflect.interface "Dog" is class, not interface
error reflect.interface "Color" is Color, not interface
error reflect.interface "helper" is func, not interface
error reflect.interface "counter" is int, not interface
error reflect.interface "lib" is module, not interface
error reflect.interface "RuntimeError" is class, not interface
error reflect.interface "lib.Canvas" is class, not interface
error reflect lookup "Dog.x": Dog is not a module
lit reflect.interface "Dog" is class, not interface
lit reflect.interface "helper" is func, not interface
lit reflect.interface "lib.Canvas" is class, not interface
value reflect.interface expects interface or name string, got class
value reflect.interface expects interface or name string, got Dog
value reflect.interface expects interface or name string, got int
value reflect.interface expects interface or name string, got null
<interface Local> interface
<interface Local> interface
`
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator:\n%s", vm, ev)
	}
}
