package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnumName_WrittenBeforeDeclaration_CompilesAndIsNotDeclaredParity(t *testing.T) {
	// Arrange
	src := `import io;
func show(any f): void {
    try {
        io.println("${f()}");
    } catch (RuntimeError e) {
        io.println(e.message);
    }
}
func plain(): any { return Color; }
func viaClosure(): any {
    let f = func(): any { return Color; };
    return f();
}
class Holder {
    func get(): any { return Color; }
    static func make(): any { return Color; }
}
class Sub extends Holder {}
func runAll(): void {
    show(plain);
    show(viaClosure);
    show(func(): any { return Sub().get(); });
    show(Holder.make);
}
runAll();
enum Color { Red, Green }
runAll();
io.println(plain() == Color);
`
	notDeclared := "\"Color\" is not declared\n"
	want := notDeclared + notDeclared + notDeclared + notDeclared +
		"<enum Color>\n<enum Color>\n<enum Color>\n<enum Color>\ntrue\n"

	// Act
	ev, vm := parityOutputs(t, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestEnumName_WrittenBeforeDeclarationInImportedModule_IsNotDeclaredParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	lib := `module enbd;
import io;
init { io.println("init: " + early()); }
export func early(): string {
    try {
        return "${Color}";
    } catch (RuntimeError e) {
        return e.message;
    }
}
export enum Color { Red }
`
	if err := os.WriteFile(filepath.Join(dir, "enbd.gb"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import io;
import enbd;
from enbd import Color;
io.println(enbd.early());
io.println("${Color} ${enbd.Color.Red}");
`
	want := "init: \"Color\" is not declared\n<enum Color>\n<enum Color> Color.Red\n"

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
