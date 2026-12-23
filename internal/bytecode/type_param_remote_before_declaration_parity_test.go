package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTypeParamBoundToLoadingModuleType_RaisesNotDeclaredOnBothBackends(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	loading := `module tploading;
import tpgeneric;
func attempt(func(): any f): string {
    try { return "${f()}"; } catch (Error e) { return "${typeof(e)}: ${e.message}"; }
}
export func readAll(): list<string> {
    return [
        attempt(func(): any { return tpgeneric.val<Shape>(); }),
        attempt(func(): any { return tpgeneric.kind<Shape>(); }),
        attempt(func(): any { return tpgeneric.val<Plain>(); }),
        attempt(func(): any { return tpgeneric.kind<Plain>(); }),
        attempt(func(): any { return tpgeneric.make<Plain>(); }),
        attempt(func(): any { return tpgeneric.make<Shape>(); }),
        attempt(func(): any { return tpgeneric.val<Dir>(); }),
        attempt(func(): any { return tpgeneric.kind<Dir>(); }),
        attempt(func(): any { return Shape.type; }),
    ];
}
export list<string> seen = readAll();
export interface Shape { func area(): int; }
export class Plain {}
export enum Dir { Up }
`
	generic := "module tpgeneric;\nexport func val<T>(): any { return T; }\nexport func kind<T>(): any { return T.type; }\nexport func make<T>(): any { return T(); }\n"
	for name, body := range map[string]string{"tploading.gb": loading, "tpgeneric.gb": generic} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	source := "import io;\nimport tploading;\nfor (line in tploading.seen) { io.println(line); }\nio.println(\"--\");\nfor (line in tploading.readAll()) { io.println(line); }\n"
	want := `RuntimeError: "Shape" is not declared
RuntimeError: "Shape" is not declared
RuntimeError: "Plain" is not declared
RuntimeError: "Plain" is not declared
RuntimeError: "Plain" is not declared
RuntimeError: "Shape" is not declared
RuntimeError: "Dir" is not declared
RuntimeError: "Dir" is not declared
RuntimeError: "Shape" is not declared
--
<interface Shape>
Shape
<class Plain>
Plain
<Plain>
TypeError: type parameter T is bound to tploading.Shape, which is not a class
<enum Dir>
Dir
Shape
`

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q\nvm=%q", ev, vm)
	}
}
