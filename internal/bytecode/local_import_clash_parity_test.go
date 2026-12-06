package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func writeLocalImportClashDonors(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	donors := map[string]string{
		"late.gb": "module late;\nexport func bump(): int {\n    return 7;\n}\n",
		"user.gb": `module user;
export func late(int x): int {
    import late;
    return late.bump() + x;
}
`,
	}
	for name, src := range donors {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestParityFunctionNamedLikeItsBodyImport(t *testing.T) {
	ev, vm := parityOutputsModulesDir(t, writeLocalImportClashDonors(t), `import io;
import user;
func late(int x): int {
    import late;
    return late.bump() + x;
}
func viaClosure(): int {
    import late;
    let f = () => late.bump();
    return f();
}
io.println(late(1));
io.println(late(2));
io.println(viaClosure());
io.println(user.late(3));
`)
	want := "8\n9\n7\n10\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}

func TestParityBodyImportsKeepTopLevelDeclarations(t *testing.T) {
	ev, vm := parityOutputsModulesDir(t, writeLocalImportClashDonors(t), `import io;
class Shape {
    func Shape() {}
    func area(): int {
        import late as Shape;
        return Shape.bump();
    }
    func name(): string {
        from late import bump;
        return "shape ${bump()}";
    }
}
enum Kind {
    A,
    B
}
const bump = 100;
func useKind(): int {
    import late as Kind;
    from late import bump;
    return Kind.bump() + bump();
}
io.println(Shape().area());
io.println(Shape().name());
io.println(useKind());
io.println(Kind.A);
io.println(bump);
if (true) {
    import late as blockLate;
    io.println(blockLate.bump());
}
`)
	want := "7\nshape 7\n14\nKind.A\n100\n7\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
