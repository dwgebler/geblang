package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInterface_UsedBeforeDeclaration_IsNotDeclaredParity(t *testing.T) {
	// Arrange
	src := `import io;
func show(any f): void {
    try {
        io.println("${f()}");
    } catch (RuntimeError e) {
        io.println(e.message);
    }
}
class Sq implements Shape {
    func area(): int { return 1; }
    func kind(): string { return "${Shape.type}"; }
}
class Big extends Sq {}
func runAll(): void {
    show(func(): any { return Shape; });
    show(func(): any { return Shape.type; });
    show(func(): any { return Sq().kind(); });
    show(func(): any { return Big().kind(); });
    show(func(): any { return Sq() instanceof Shape; });
    show(func(): any { return Big().twice(); });
}
runAll();
interface Shape {
    func area(): int;
    func twice(): int { return this.area() * 2; }
}
runAll();
`
	notDeclared := "\"Shape\" is not declared\n"
	want := notDeclared + notDeclared + notDeclared + notDeclared + "true\n2\n" +
		"<interface Shape>\nShape\nShape\nShape\ntrue\n2\n"

	// Act
	ev, vm := parityOutputs(t, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestInterface_UsedBeforeDeclarationInImportedModule_IsNotDeclaredParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	lib := `module ibd;
import io;
init { io.println("init: " + early()); }
export func early(): string {
    try {
        return "${Shape} ${Shape.type}";
    } catch (RuntimeError e) {
        return e.message;
    }
}
export interface Shape {
    func area(): int;
}
`
	if err := os.WriteFile(filepath.Join(dir, "ibd.gb"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import io;
import ibd;
from ibd import Shape;
io.println(ibd.early());
io.println("${Shape} ${Shape.type} ${ibd.Shape.type}");
`
	want := "init: \"Shape\" is not declared\n<interface Shape> Shape\n<interface Shape> Shape Shape\n"

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
