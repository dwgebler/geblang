package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityReflectImmutable_ClassByNameAndEnumeration_KeepDecorator(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	donor := "module immlookup;\n@immutable\nexport class Far { int a = 0; }\n"
	if err := os.WriteFile(filepath.Join(dir, "immlookup.gb"), []byte(donor), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import reflect;
import immlookup;

@immutable
class Local { int a = 0; }

func names(any cls): string {
    list<string> out = [];
    for (any d in reflect.decorators(cls)) {
        out.push(d["name"] as string);
    }
    return out.join(",");
}

io.println("${names(reflect.class("Local"))}|${names(reflect.class("immlookup.Far"))}");
for (any c in reflect.classes()) {
    string name = reflect.className(c);
    if (name == "Local" || name == "Far") {
        io.println("${name}:${names(c)}");
    }
}
`

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := "immutable|immutable\nLocal:immutable\nFar:immutable\n"
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
