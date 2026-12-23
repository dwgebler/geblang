package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTypeValue_FieldAssignment_IsUnknownMethodParity(t *testing.T) {
	// Arrange
	src := `import io;
func show(any f): void {
    try {
        io.println("${f()}");
    } catch (RuntimeError e) {
        io.println(e.message);
    }
}
func rhs(): int {
    io.println("rhs");
    return 1;
}
class Box {
    any t = string;
    func write(): string {
        this.t.label = 1;
        return "written";
    }
}
any t = int;
show(func(): any { t.x = rhs(); return "set"; });
show(func(): any { t.x += 1; return "add"; });
show(func(): any { t.x++; return "inc"; });
show(func(): any { t?.x = 1; return "optional"; });
show(func(): any { typeof(3).name = "n"; return "typeof"; });
show(func(): any { return Box().write(); });
show(func(): any { int.x = 1; return "direct"; });
`
	want := "rhs\nunknown method Type.x\nunknown method Type.x\nunknown method Type.x\nunknown method Type.x\n" +
		"unknown method Type.name\nunknown method Type.label\nunknown method Type.x\n"

	// Act
	ev, vm := parityOutputs(t, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestTypeValue_FieldAssignmentAcrossModules_IsUnknownMethodParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	lib := `module tvfa;
export any t = int;
export func write(any v): void { v.y = 2; }
`
	if err := os.WriteFile(filepath.Join(dir, "tvfa.gb"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import io;
import tvfa;
try { tvfa.t.x = 1; } catch (RuntimeError e) { io.println(e.message); }
try { tvfa.write(string); } catch (RuntimeError e) { io.println(e.message); }
`
	want := "unknown method Type.x\nunknown method Type.y\n"

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
