package bytecode_test

import "testing"

func TestParityHeldEnumCall_IsNotCallable(t *testing.T) {
	// Arrange
	modules := map[string]string{
		"lib.gb": `module lib;
export enum Color { RED, GREEN }
export func call(any v): string {
    try { return "${v()}"; } catch (Error e) { return "${typeof(e)}: ${e.message}"; }
}
`,
	}
	main := `import io;
import lib;
from lib import Color as Hue;
enum Dir { UP, DOWN }
func attempt(func(): any f): string {
    try { return "${f()}"; } catch (Error e) { return "${typeof(e)}: ${e.message}"; }
}
func side(): int { io.println("side"); return 1; }
class Holder { func call(any v): any { return v(); } }
any x = Dir;
any y = lib.Color;
let all = [Dir];
io.println(attempt(func(): any { return x(); }));
io.println(attempt(func(): any { return x(1, 2); }));
io.println(attempt(func(): any { return x(side()); }));
io.println(attempt(func(): any { return y(); }));
io.println(attempt(func(): any { return Hue(); }));
io.println(attempt(func(): any { return Dir(); }));
io.println(attempt(func(): any { return all[0](); }));
io.println(attempt(func(): any { return Holder().call(Dir); }));
io.println(lib.call(Dir));
io.println(lib.call(Hue));
io.println([x == Dir, Dir.DOWN]);
`
	want := "RuntimeError: x is not callable\n" +
		"RuntimeError: x is not callable\n" +
		"RuntimeError: x is not callable\n" +
		"RuntimeError: y is not callable\n" +
		"RuntimeError: Hue is not callable\n" +
		"RuntimeError: Dir is not callable\n" +
		"RuntimeError: all[0] is not callable\n" +
		"RuntimeError: v is not callable\n" +
		"RuntimeError: v is not callable\n" +
		"RuntimeError: v is not callable\n" +
		"[true, Dir.DOWN]\n"

	// Act
	eval, vm := parityModuleOutputs(t, modules, main)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
