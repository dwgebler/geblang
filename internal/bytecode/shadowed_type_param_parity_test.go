package bytecode_test

import "testing"

func TestMethodTypeParamHidesClassBindingOnBothBackends(t *testing.T) {
	// Arrange
	dir := moduleDirFor(t, map[string]string{"lib": `module lib;
export class Holder<T> {
    func probe<T>(T seed, any x): string {
        let out = [];
        try { list<T> xs = [x]; out.push("list"); } catch (TypeError e) { out.push("-"); }
        out.push("${x instanceof T}");
        try { let w = Wrap<T>(x); out.push("wrap"); } catch (TypeError e) { out.push("-"); }
        let f = func(): string {
            try { list<T> ys = [x]; return "closure"; } catch (TypeError e) { return "-"; }
        };
        out.push(f());
        return out.join(" ");
    }
}
export class Wrap<T> {
    T v;
    func Wrap(T v) { this.v = v; }
}
`})
	source := `import io;
import lib;
class Sub<U> extends lib.Holder<U> {}
let h = lib.Holder<float>();
io.println(h.probe("a", "b"));
io.println(h.probe("a", 1.5f));
io.println(h.probe<int>(1, 2));
io.println(Sub<float>().probe("a", "b"));
io.println(Sub<float>().probe("a", 2.5f));
`

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, source)

	// Assert
	want := "list true wrap closure\n- false - -\nlist true wrap closure\nlist true wrap closure\n- false - -\n"
	if ev != want || vm != want {
		t.Fatalf("method type parameter shadowing:\nevaluator: %q\nvm: %q\nwant: %q", ev, vm, want)
	}
}
