package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTypeSelector_ImportedInterfacesAndModuleAliases_NameTheirTypeParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	files := map[string]string{
		"tsother.gb": `module tsother;
export type Num = int;
export type Lst = list<string>;
`,
		"tsshapes.gb": `module tsshapes;
import tsother;
export interface Shape {}
export class User {}
export class Box<T> {}
export type Num = int;
export type Gadget = User;
export type Shaped = Shape;
export type Lst = list<int>;
export type Chain = tsother.Num;
export type ChainL = tsother.Lst;
export type IB = Box<int>;
export enum Color { Red }
`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	src := `import io;
import tsshapes as lib;
from tsshapes import Shape, Shape as S, Shaped;
func show(any f): void {
    try {
        io.println("${f()}");
    } catch (TypeError e) {
        io.println("TypeError: ${e.message}");
    }
}
func shadow(any lib): string { return "${lib.type}"; }
func inFn(): string { return "${lib.Num.type} ${lib.Shape.type} ${S.type}"; }
show(func(): any { return lib.Shape.type; });
show(func(): any { return Shape.type; });
show(func(): any { return S.type; });
show(func(): any { return Shaped.type; });
show(func(): any { return lib.Shaped.type; });
show(func(): any { any i = lib.Shape; return i.type; });
show(func(): any { any i = S; return i.type; });
show(func(): any { return lib.Num.type; });
show(func(): any { return lib.Chain.type; });
show(func(): any { return lib.Gadget.type; });
show(func(): any { return lib.IB.type; });
show(func(): any { return lib.Color.type; });
show(func(): any { return lib.Lst.type; });
show(func(): any { return lib.ChainL.type; });
show(func(): any { return shadow(1); });
show(func(): any { return inFn(); });
io.println(lib.Num.type == int);
`
	want := "Shape\nShape\nShape\nShape\nShape\ninterface\ninterface\nint\nint\nUser\nBox\nColor\n" +
		"TypeError: type alias lib.Lst is list<int>, which is not a class\n" +
		"TypeError: type alias lib.ChainL is list<string>, which is not a class\n" +
		"int\nint Shape Shape\ntrue\n"

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
