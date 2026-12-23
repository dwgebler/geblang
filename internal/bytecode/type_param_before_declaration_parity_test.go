package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const typeParamBeforeDeclarationSource = `import io;
func attempt(func(): any f): string {
    try { return "${f()}"; } catch (Error e) { return "${typeof(e)}: ${e.message}"; }
}
class Holder<T> {
    func get(): any { return T; }
    func kind(): any { return T.type; }
}
func val<T>(): any { return T; }
func kind<T>(): any { return T.type; }
func make<T>(): any { return T(); }
func viaClosure<T>(): any { let f = func(): any { return T; }; return f(); }
func inferred<T>(T x): any { return T; }
func readAll(): list<string> {
    return [
        attempt(func(): any { return val<Shape>(); }),
        attempt(func(): any { return kind<Shape>(); }),
        attempt(func(): any { return Holder<Shape>().get(); }),
        attempt(func(): any { return Holder<Shape>().kind(); }),
        attempt(func(): any { return val<Gen<int>>(); }),
        attempt(func(): any { return Holder<Gen<int>>().get(); }),
        attempt(func(): any { return val<Plain>(); }),
        attempt(func(): any { return val<Box<int>>(); }),
        attempt(func(): any { return make<Plain>(); }),
        attempt(func(): any { return make<Box<int>>(); }),
        attempt(func(): any { return viaClosure<Shape>(); }),
        attempt(func(): any { return val<Color>(); }),
        attempt(func(): any { return kind<Color>(); }),
        attempt(func(): any { return Shape.type; }),
        attempt(func(): any { return inferred(1); }),
    ];
}
for (line in readAll()) { io.println(line); }
interface Shape { func area(): int; }
interface Gen<X> { func get(): X; }
enum Color { Red }
class Box<X> {}
class Plain {}
io.println("--");
for (line in readAll()) { io.println(line); }
io.println(inferred(Plain()));
`

const typeParamBeforeDeclarationWant = `RuntimeError: "Shape" is not declared
RuntimeError: "Shape" is not declared
RuntimeError: "Shape" is not declared
RuntimeError: "Shape" is not declared
RuntimeError: "Gen" is not declared
RuntimeError: "Gen" is not declared
RuntimeError: "Plain" is not declared
RuntimeError: "Box" is not declared
RuntimeError: "Plain" is not declared
RuntimeError: "Box" is not declared
RuntimeError: "Shape" is not declared
RuntimeError: "Color" is not declared
RuntimeError: "Color" is not declared
RuntimeError: "Shape" is not declared
int
--
<interface Shape>
Shape
<interface Shape>
Shape
<interface Gen>
<interface Gen>
<class Plain>
<class Box<int>>
<Plain>
<Box>
<interface Shape>
<enum Color>
Color
Shape
int
<class Plain>
`

func TestTypeParamBoundBeforeDeclaration_RaisesOnBothBackends(t *testing.T) {
	// Act
	ev, vm := parityOutputs(t, typeParamBeforeDeclarationSource)

	// Assert
	if ev != typeParamBeforeDeclarationWant || vm != typeParamBeforeDeclarationWant {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}

func TestTypeParamBoundBeforeDeclaration_InsideImportedModule(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	module := `module tpdecl;
export func val<T>(): any { return T; }
func attempt(func(): any f): string {
    try { return "${f()}"; } catch (Error e) { return "${typeof(e)}: ${e.message}"; }
}
export func early(): list<string> {
    return [attempt(func(): any { return val<Local>(); }), attempt(func(): any { return val<LocalC>(); })];
}
export list<string> before = early();
interface Local { func f(): int; }
class LocalC {}
export interface Pub { func g(): int; }
`
	if err := os.WriteFile(filepath.Join(dir, "tpdecl.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := "import io;\nimport tpdecl;\nio.println(tpdecl.before);\nio.println(tpdecl.early());\nio.println(tpdecl.val<tpdecl.Pub>());\n"
	want := `["RuntimeError: \"Local\" is not declared", "RuntimeError: \"LocalC\" is not declared"]
["<interface Local>", "<class LocalC>"]
<interface Pub>
`

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}
