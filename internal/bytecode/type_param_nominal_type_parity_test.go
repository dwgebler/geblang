package bytecode_test

import "testing"

func TestParityTypeParamType_InterfaceAndEnumBindingsGiveTheirName(t *testing.T) {
	// Arrange
	modules := map[string]string{
		"shapes.gb": `module shapes;
export interface Shape { func area(): int; }
export enum Color { RED; GREEN; }
export class Sq implements Shape { func area(): int { return 1; } }
export func name<T>(T x): string {
    try { return "${T.type}"; } catch (TypeError e) { return e.message; }
}
`,
	}
	main := `import io;
import shapes;
from shapes import Shape, Color as Hue;
interface Local { func f(): int; }
enum Dir { UP; }
class L1 implements Local { func f(): int { return 1; } }
type LS = Local;
func name<T>(T x): string {
    try { return "${T.type}"; } catch (TypeError e) { return e.message; }
}
func value<T>(T x): string {
    try { let v = T; return "${v}"; } catch (TypeError e) { return e.message; }
}
func outer<U>(U x): string { return name<U>(x); }
class Holder<T> {
    func kind(): string { return "${T.type}"; }
}
?Local none = null;
io.println(name<Local>(L1()));
io.println(name(Dir.UP));
io.println(name<Dir>(Dir.UP));
io.println(name<LS>(L1()));
io.println(name<Shape>(shapes.Sq()));
io.println(name<shapes.Shape>(shapes.Sq()));
io.println(name(Hue.GREEN));
io.println(name<shapes.Color>(shapes.Color.RED));
io.println(shapes.name<Local>(L1()));
io.println(shapes.name(Dir.UP));
io.println(shapes.name<Shape>(shapes.Sq()));
io.println(shapes.name(shapes.Color.RED));
io.println(outer<Local>(L1()));
io.println(Holder<Dir>().kind());
io.println(name<L1>(L1()));
io.println(name<list<int>>([1]));
io.println(name<?Local>(none));
io.println(name<int|string>(1));
io.println(value<Local>(L1()));
io.println(value(Dir.UP));
`
	want := "Local\nDir\nDir\nLocal\nShape\nShape\nColor\nColor\nLocal\nDir\nShape\nColor\nLocal\nDir\nL1\n" +
		"type parameter T is bound to list<int>, which is not a class\n" +
		"type parameter T is bound to ?Local, which is not a class\n" +
		"type parameter T is bound to int | string, which is not a class\n" +
		"<interface Local>\n" +
		"<enum Dir>\n"

	// Act
	eval, vm := parityModuleOutputs(t, modules, main)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
