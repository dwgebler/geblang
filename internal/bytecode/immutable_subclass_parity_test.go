package bytecode_test

import (
	"path/filepath"
	"testing"
)

func TestParityImmutableSubclassesAreFrozen(t *testing.T) {
	dir, err := filepath.Abs("../../tests/crossmodule")
	if err != nil {
		t.Fatal(err)
	}
	ev, vm := parityOutputsModulesDir(t, dir, `import io;
import reflect;
import immutable_subclass_donor as donor;
@immutable
class Animal {
    string name;
    func Animal(string name) { this.name = name; }
}
class Dog extends Animal {
    ?string breed;
    func Dog(string name, ?string breed = null) { parent(name); this.breed = breed; }
}
class Circle extends donor.Shape {
    int radius;
    func Circle(int radius) { parent("circle"); this.radius = radius; }
}
class Pin extends donor.Marker {
    string label = "pin";
}
func attempt(string label, callable mutate): void {
    try {
        mutate();
        io.println("${label}: changed");
    } catch (ImmutableError e) {
        io.println("${label}: ${e.message}");
    }
}
let d = Dog("Rex", breed: "Lab");
let c = Circle(3);
let p = Pin();
let s = donor.square(2);
attempt("own", func(): void { d.breed = "Pug"; });
attempt("inherited", func(): void { d.name = "Max"; });
attempt("cross-module parent", func(): void { c.radius = 4; });
attempt("no constructor", func(): void { p.label = "tack"; });
attempt("built in donor", func(): void { s.side = 5; });
reflect.setField(d, "breed", "Pug");
io.println([d.name, d.breed, c.name, s.name]);
`)
	want := "own: cannot modify frozen instance of Dog\ninherited: cannot modify frozen instance of Dog\ncross-module parent: cannot modify frozen instance of Circle\nno constructor: cannot modify frozen instance of Pin\nbuilt in donor: cannot modify frozen instance of Square\n[\"Rex\", \"Pug\", \"circle\", \"square\"]\n"
	if ev != want || vm != want {
		t.Fatalf("immutable subclasses:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
