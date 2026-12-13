package bytecode_test

import "testing"

func TestTypeParameterLocalsAreCheckedAndWidenedOnBothBackends(t *testing.T) {
	// Arrange
	dir := moduleDirFor(t, map[string]string{"lib": `module lib;
export class Box<T> {
    T v;
    func Box(T v) { this.v = v; }
    func keep(any x): string {
        try { T held = x; return "${typeof(held)}"; } catch (TypeError e) { return e.message; }
    }
    func reassign(any x): string {
        try { T held = this.v; held = x; return "${typeof(held)}"; } catch (TypeError e) { return e.message; }
    }
    func opt(any x): string {
        try { ?T held = x; return "${typeof(held)}"; } catch (TypeError e) { return e.message; }
    }
}
`})
	source := `import io;
import lib;
class FloatBox extends lib.Box<float> {
    func FloatBox() { parent(0); }
}
class Local<T> {
    func either(any x): string {
        try { T | string held = x; return "${typeof(held)}"; } catch (TypeError e) { return e.message; }
    }
    func shadow<T>(T seed, any x): string {
        try { T held = x; return "${typeof(held)}"; } catch (TypeError e) { return e.message; }
    }
}
func copyLast<T>(T a, T b): string { T best = b; return "${typeof(b)} ${typeof(best)}"; }
func gen<T>(T seed, any x): string {
    try { T held = x; return "${typeof(held)}"; } catch (TypeError e) { return e.message; }
}
let b = lib.Box<decimal>(1.0);
io.println("${b.keep(2)} | ${b.keep("s")} | ${b.reassign(3)} | ${b.reassign(true)}");
io.println("${b.opt(null)} | ${b.opt(1.5f)}");
io.println("${FloatBox().keep(4)} | ${lib.Box(1).keep("s")}");
let l = Local<float>();
io.println("${l.either("s")} | ${l.either(1)} | ${l.shadow("a", "b")} | ${l.shadow("a", 1)}");
io.println("${gen<decimal>(1.0, 2)} | ${gen(1, 2.5)}");
any dec = 1.5;
any whole = 3;
io.println(copyLast(dec, whole));
`

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, source)

	// Assert
	want := "decimal | type error: cannot assign string to T (decimal) | decimal | type error: cannot assign bool to T (decimal)\n" +
		"null | type error: cannot assign float to ?T (?decimal)\n" +
		"float | type error: cannot assign string to T (int)\n" +
		"string | float | string | type error: cannot assign int to T (string)\n" +
		"decimal | type error: cannot assign decimal to T (int)\n" +
		"int decimal\n"
	if ev != want || vm != want {
		t.Fatalf("type parameter locals:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
