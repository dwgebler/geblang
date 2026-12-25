package bytecode_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const reflectedStaticLib = `module statlib;
import reflect;
export func deco(callable f): callable { return func(int a, int b = 5, int c = 9): any { return f(a, b, c); }; }
export class L {
    static func mid(int a, int b = 5, int c = 9): string { return "${a} ${b} ${c}"; }
    static async func slow(int a, int b = 5, int c = 9): string { return "${a} ${b} ${c}"; }
    @deco
    static func wrapped(int a, int b = 5, int c = 9): string { return "${a} ${b} ${c}"; }
    static func over(int a, int b = 5, int c = 9): string { return "int ${a} ${b} ${c}"; }
    static func over(string a, int b = 5, int c = 9): string { return "str ${a} ${b} ${c}"; }
}
export func own(string name): any { return reflect.staticMethod(L, name); }
export func call(any f): any { return f(a: 1, c: 3); }
`

const reflectedStaticProgram = `import async;
import io;
import reflect;
import statlib;
from statlib import deco;
class M {
    static func mid(int a, int b = 5, int c = 9): string { return "${a} ${b} ${c}"; }
    static async func slow(int a, int b = 5, int c = 9): string { return "${a} ${b} ${c}"; }
    @deco
    static func wrapped(int a, int b = 5, int c = 9): string { return "${a} ${b} ${c}"; }
    static func over(int a, int b = 5, int c = 9): string { return "int ${a} ${b} ${c}"; }
    static func over(string a, int b = 5, int c = 9): string { return "str ${a} ${b} ${c}"; }
}
class Sub extends M {}
class Far extends statlib.L {}
async func settle(any value): any { if (value instanceof async.Task) { return await value; } return value; }
func show(string label, callable f): void {
    try { io.println("${label}: ${await settle(f())}"); } catch (Error e) { io.println("${label}: ${e.class} ${e.message} line ${e.stackTrace().first().line()}"); }
}
for (name in ["mid", "slow", "wrapped", "over"]) {
    for (f in [reflect.staticMethod(M, name), reflect.staticMethod(Sub, name), reflect.staticMethod(statlib.L, name), reflect.staticMethod(Far, name), statlib.own(name)]) {
        show(name, () => f(a: 1, c: 3));
        show(name, () => f(1, c: 3));
        show(name, () => f(c: 3, a: 1));
        show(name, () => async.call(f, a: 1, c: 3));
        show(name, () => statlib.call(f));
        show("unknown", () => f(a: 1, zzz: 3));
        show("missing", () => f(b: 1));
        show("type", () => f(a: false, c: 3));
    }
}
func deferred(any f): any { defer f(a: 1, c: 3); return "deferred"; }
show("defer", () => deferred(reflect.staticMethod(M, "mid")));
`

func TestReflectedStaticMethod_NamedArguments_BindAgainstItsOwnSignature(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "statlib.gb"), []byte(reflectedStaticLib), 0o644); err != nil {
		t.Fatal(err)
	}

	ev, vm := parityOutputsModulesDir(t, dir, reflectedStaticProgram)

	if got := strings.Count(ev, "1 5 3\n"); got != 100 {
		t.Fatalf("evaluator bound %d of 100 calls: %s", got, ev)
	}
	if ev != vm {
		t.Fatalf("evaluator: %s\nvm: %s", ev, vm)
	}
}
