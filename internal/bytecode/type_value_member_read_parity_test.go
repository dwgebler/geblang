package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTypeValue_MemberReadOnHeldType_IsUnknownMethodParity(t *testing.T) {
	// Arrange
	src := `import io;
class Foo { static int x = 1; }
enum Color { Red, Green }
class K {
    func read(any t): any { return t.anything; }
}
func gen<T>(): any { return T.nosuch; }
func show(any f): void {
    try {
        io.println("${f()}");
    } catch (Error e) {
        io.println(e.message);
    }
}
any t = string;
any i = int;
show(func(): any { return t.nosuch; });
show(func(): any { return i.compare; });
show(func(): any { return typeof(3).anything; });
show(func(): any { return t.name; });
show(func(): any { return t.kind; });
show(func(): any { return typeof(Foo()).x; });
show(func(): any { return typeof(Color.Red).Red; });
show(func(): any { return typeof(show).nosuch; });
show(func(): any { return gen<int>(); });
show(func(): any { return K().read(int); });
show(func(): any { return t?.nosuch; });
show(func(): any { int n = 1; return n.type.nosuch; });
show(func(): any { any c = int; c.x += 1; return c; });
show(func(): any { return "${i.x}"; });
show(func(): any { return t.type; });
show(func(): any { return int.nosuch; });
show(func(): any { return gen<Foo>(); });
`
	want := "unknown method Type.nosuch\nunknown method Type.compare\nunknown method Type.anything\n" +
		"unknown method Type.name\nunknown method Type.kind\nunknown method Type.x\nunknown method Type.Red\n" +
		"unknown method Type.nosuch\nunknown method Type.nosuch\nunknown method Type.anything\n" +
		"unknown method Type.nosuch\nunknown method Type.nosuch\nunknown method Type.x\nunknown method Type.x\n" +
		"Type\nint has no static member nosuch\nunknown static member Foo.nosuch\n"

	// Act
	ev, vm := parityOutputs(t, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm %q\nwant %q", ev, vm, want)
	}
}

func TestTypeValue_MemberReadOnImportedTypeValue_IsUnknownMethodParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	lib := `module tvmembers;
export any held = int;
export func give(): any { return typeof("x"); }
export func readIn(any t): string {
    try {
        let h = t.nosuch;
        return "read";
    } catch (Error e) {
        return e.message;
    }
}
`
	if err := os.WriteFile(filepath.Join(dir, "tvmembers.gb"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import io;
import tvmembers as tv;
func show(any f): void {
    try {
        io.println("${f()}");
    } catch (Error e) {
        io.println(e.message);
    }
}
show(func(): any { return tv.held.nosuch; });
show(func(): any { return tv.give().name; });
show(func(): any { return tv.readIn(string); });
show(func(): any { return tv.held.type; });
`
	want := "unknown method Type.nosuch\nunknown method Type.name\nunknown method Type.nosuch\nType\n"

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
