package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTypeSelector_CompositeAliases_RaiseLikeTypeParameterBindingsParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	lib := `module compalias;
export class Box<T> {}
export type Lst = list<int>;
export type Un = int|string;
export type Nl = ?int;
export type IB = Box<int>;
`
	if err := os.WriteFile(filepath.Join(dir, "compalias.gb"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import io;
import compalias as lm;
from compalias import Lst, Un, Nl, IB;
class Box<T> {}
type Num = int;
type L = list<Num>;
type GB = Box<int>;
type RB = lm.Box<string>;
type RL = lm.Lst;
type NB = ?Box<int>;
type D = dict<string, int>;
type U = int|string;
func show(any f): void {
    try {
        io.println("${f()}");
    } catch (TypeError e) {
        io.println("TypeError: ${e.message}");
    }
}
func shadowed(): string {
    list<int> L = [1];
    return "${L.type}";
}
func inGeneric<T>(): any { return D.type; }
show(func(): any { return L.type; });
show(func(): any { return GB.type; });
show(func(): any { return RB.type; });
show(func(): any { return RL.type; });
show(func(): any { return NB.type; });
show(func(): any { return D.type; });
show(func(): any { return U.type; });
show(func(): any { return Lst.type; });
show(func(): any { return Un.type; });
show(func(): any { return Nl.type; });
show(func(): any { return IB.type; });
show(func(): any { return inGeneric<int>(); });
io.println(shadowed());
`
	want := "TypeError: type alias L is list<int>, which is not a class\n" +
		"Box\nBox\n" +
		"TypeError: type alias RL is list<int>, which is not a class\n" +
		"TypeError: type alias NB is ?Box<int>, which is not a class\n" +
		"TypeError: type alias D is dict<string, int>, which is not a class\n" +
		"TypeError: type alias U is int | string, which is not a class\n" +
		"TypeError: type alias Lst is list<int>, which is not a class\n" +
		"TypeError: type alias Un is int | string, which is not a class\n" +
		"TypeError: type alias Nl is ?int, which is not a class\n" +
		"Box\n" +
		"TypeError: type alias D is dict<string, int>, which is not a class\n" +
		"list\n"

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
