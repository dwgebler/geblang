package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTypeSelector_TypeParametersAndAliases_NameTheirTypeParity(t *testing.T) {
	// Arrange
	src := `import io;
class User {}
interface Shape {}
class Box<T> {
    func kind(): string { return "${T.type}"; }
    func both<U>(U x): string { return "${U.type} ${T.type}"; }
    static func make<U>(U x): string { return "${U.type}"; }
    func nested(): string {
        func(): string f = func(): string { return "${T.type}"; };
        return f();
    }
}
type Num = int;
type Num2 = Num;
type Person = User;
type Shaped = Shape;
func kindOf<T>(T x): string { return "${T.type}"; }
func held<T>(): string {
    any v = T;
    return "${v.type}";
}
func named<T>(): string { return "${T.type}"; }
io.println(kindOf(1));
io.println(kindOf(User()));
io.println(kindOf<Num>(2));
io.println(Box<string>().kind());
io.println(Box<string>().both(User()));
io.println(Box.make(1.5));
io.println(Box<bool>().nested());
io.println(named<Box<int>>());
io.println(held<Box<int>>());
io.println("${Num.type} ${Num2.type} ${Person.type} ${Shaped.type} ${Shape.type}");
io.println(Num.type == int);
io.println(kindOf(3) == "${int.type}");
`
	want := "int\nUser\nint\nstring\nUser string\ndecimal\nbool\nBox\nBox\nint int User Shape Shape\ntrue\ntrue\n"

	// Act
	ev, vm := parityOutputs(t, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}

func TestTypeSelector_CrossModuleTypeParametersAndAliases_NameTheirTypeParity(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	lib := `module typesel;
export class User {}
export type Num = int;
export type Gadget = User;
export func kindOf<T>(T x): string { return "${T.type}"; }
export class Holder<T> {
    func kind(): string { return "${T.type}"; }
    static func make<U>(U x): string { return "${U.type}"; }
}
`
	if err := os.WriteFile(filepath.Join(dir, "typesel.gb"), []byte(lib), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `import io;
import typesel as lib;
from typesel import Num as LNum, Gadget;
class User {}
type Remote = lib.User;
func shadowed(): string {
    string LNum = "x";
    return "${LNum.type}";
}
io.println(lib.kindOf(User()));
io.println(lib.kindOf(lib.User()));
io.println(lib.Holder<User>().kind());
io.println(lib.Holder.make<float>(1f));
io.println(lib.Holder.make<LNum>(1) + lib.kindOf<LNum>(2));
io.println("${LNum.type} ${Gadget.type} ${Remote.type}");
io.println(shadowed());
`
	want := "User\nUser\nUser\nfloat\nintint\nint User User\nstring\n"

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, src)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q, vm %q, want %q", ev, vm, want)
	}
}
