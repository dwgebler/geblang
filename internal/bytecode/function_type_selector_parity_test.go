package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTypeSelector_OnFunctionValues_IsFuncParity(t *testing.T) {
	// Arrange
	src := `import io;
func early(): string { return "${later.type}"; }
func later(): int { return 1; }
func over(int x): int { return x; }
func over(string x): string { return x; }
func keep(any f): any { return f; }
@keep
func decorated(): int { return 1; }
class C {
    func m(): int { return 1; }
    static func s(): int { return 2; }
    func own(): string { return "${this.m.type}"; }
}
class D extends C {}
func outer(): string {
    func inner(): int { return 1; }
    return "${inner.type}";
}
io.println(later.type);
io.println(over.type);
io.println(decorated.type);
io.println(early());
io.println(outer());
let cl = func(): int { return 1; };
io.println(cl.type);
io.println(C().m.type);
io.println(C.s.type);
io.println(D().own());
io.println(later.type == typeof(later));
io.println(later.type.type);
`
	want := "func\nfunc\nfunc\nfunc\nfunc\nfunc\nfunc\nfunc\nfunc\ntrue\nType\n"

	// Act
	ev, vm := parityOutputs(t, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestTypeSelector_OnImportedFunctions_IsFuncParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	lib := `module ftypes;
export func mf(): int { return 1; }
export func own(): string { return "${mf.type}"; }
export class Q { static func s(): int { return 2; } }
`
	if err := os.WriteFile(filepath.Join(dir, "ftypes.gb"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import io;
import ftypes as ft;
from ftypes import mf;
io.println(ft.mf.type);
io.println(mf.type);
io.println(ft.own());
io.println(ft.Q.s.type);
`
	want := "func\nfunc\nfunc\nfunc\n"

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
