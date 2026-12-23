package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTypeSelector_ClassBeforeDeclaration_IsNotDeclaredParity(t *testing.T) {
	// Arrange
	src := `import io;
func show(any f): void {
    try {
        io.println("${f()}");
    } catch (RuntimeError e) {
        io.println(e.message);
    }
}
func runAll(): void {
    show(func(): any { return Later.type; });
    show(func(): any { return Child.type; });
    show(func(): any { return LA.type; });
    show(func(): any { return Later().own(); });
    show(func(): any { return S.n; });
}
runAll();
class Later {
    func own(): string { return "${Later.type}"; }
}
class Child extends Later {}
type LA = Later;
class S {
    static string n = S.name();
    static func name(): string { return "${S.type}"; }
}
runAll();
`
	want := "\"Later\" is not declared\n\"Child\" is not declared\n\"Later\" is not declared\n\"Later\" is not declared\n\"S\" is not declared\n" +
		"Later\nChild\nLater\nLater\nS\n"

	// Act
	ev, vm := parityOutputs(t, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestTypeSelector_ClassBeforeDeclarationInImportedModule_IsNotDeclaredParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	lib := `module ctbd;
import io;
init { io.println("init: " + early()); }
export func early(): string {
    try {
        return "${Later.type}";
    } catch (RuntimeError e) {
        return e.message;
    }
}
export class Later {}
`
	if err := os.WriteFile(filepath.Join(dir, "ctbd.gb"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import io;
import ctbd;
from ctbd import Later;
io.println(ctbd.early());
io.println(ctbd.Later.type);
io.println(Later.type);
`
	want := "init: \"Later\" is not declared\nLater\nLater\nLater\n"

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
