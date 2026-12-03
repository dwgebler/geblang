package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocalShadowingClassNameCallsTheBinding(t *testing.T) {
	source := `import io;
class Foo {
    static int x = 1;
    static func make(): string { return "static"; }
    func who(): string { return "foo"; }
}
interface Shape { func area(): int; }
enum Color { Red, Green }
func localShadow(): void {
    let Foo = func(): string { return "closure"; };
    io.println(typeof(Foo()));
}
func paramShadow(any Foo): void {
    io.println(Foo());
}
func upvalueShadow(): void {
    let Foo = func(): string { return "upvalue"; };
    let inner = func(): string { return Foo(); };
    io.println(inner());
}
func spreadShadow(): void {
    let Foo = func(int a, int b): int { return a + b; };
    io.println(Foo(...[1, 2]));
    io.println(Foo(b: 1, a: 5));
}
func tailShadow(): string {
    let Foo = func(): string { return "tail"; };
    return Foo();
}
func typedShadow(): string {
    let Foo = func(): string { return "typed"; };
    string s = Foo();
    return s;
}
func otherKinds(): void {
    let Shape = func(): string { return "shape closure"; };
    let Color = func(): string { return "color closure"; };
    let RuntimeError = func(): string { return "error closure"; };
    io.println(Shape());
    io.println(Color());
    io.println(typeof(RuntimeError()));
}
func typePositions(): void {
    let real = Foo();
    let Foo = 3;
    io.println(real instanceof Foo);
    io.println(typeof(real as Foo));
}
class Holder {
    func run(): string {
        let Foo = func(): string { return "in method"; };
        return Foo();
    }
}
class SubHolder extends Holder {}
localShadow();
paramShadow(func(): string { return "param"; });
upvalueShadow();
spreadShadow();
io.println(tailShadow());
io.println(typedShadow());
otherKinds();
typePositions();
io.println(Holder().run());
io.println(SubHolder().run());
io.println(Foo().who());
io.println(Foo.make());
`
	ev, vm := parityOutputs(t, source)
	want := "string\nparam\nupvalue\n3\n6\ntail\ntyped\nshape closure\ncolor closure\nRuntimeError\ntrue\nFoo\nin method\nin method\nfoo\nstatic\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}

func TestLocalShadowingImportedClassNameCallsTheBinding(t *testing.T) {
	dir := t.TempDir()
	module := `module shadowwidgets;
export class Widget {
    func name(): string { return "widget"; }
}
`
	if err := os.WriteFile(filepath.Join(dir, "shadowwidgets.gb"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
from shadowwidgets import Widget;
func shadowImported(): string {
    let Widget = func(): string { return "closure"; };
    string s = Widget();
    return s;
}
class Sub extends Widget {
    func run(): string {
        let Widget = func(): string { return "in sub"; };
        return Widget();
    }
}
io.println(shadowImported());
io.println(Widget().name());
io.println(Sub().run());
io.println(Sub().name());
`
	ev, vm := parityOutputsModulesDir(t, dir, source)
	want := "closure\nwidget\nin sub\nwidget\n"
	if ev != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, want)
	}
	if vm != want {
		t.Fatalf("vm output:\n%s\nwant:\n%s", vm, want)
	}
}
