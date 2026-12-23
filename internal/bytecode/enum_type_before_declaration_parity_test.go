package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTypeSelector_EnumDeclaredLater_CompilesParity(t *testing.T) {
	// Arrange
	src := `import io;
func show(any f): void {
    try {
        io.println("${f()}");
    } catch (RuntimeError e) {
        io.println(e.message);
    }
}
func early(): any { return Color.type; }
func runAll(): void {
    show(early);
    show(func(): any { return Color.type; });
}
runAll();
enum Color { Red }
runAll();
`
	want := "\"Color\" is not declared\n\"Color\" is not declared\nColor\nColor\n"

	// Act
	ev, vm := parityOutputs(t, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestTypeSelector_EnumDeclaredLaterInImportedModule_CompilesParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	lib := `module etbd;
import io;
init { io.println("init: " + early()); }
export func early(): string {
    try {
        return "${Color.type}";
    } catch (RuntimeError e) {
        return e.message;
    }
}
export enum Color { Red }
`
	if err := os.WriteFile(filepath.Join(dir, "etbd.gb"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import io;
import etbd;
io.println(etbd.early());
io.println(etbd.Color.type);
`
	want := "init: \"Color\" is not declared\nColor\nColor\n"

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
